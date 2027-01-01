package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Item é uma mensagem recebida, a caminho da cadeia de filtros.
type Item struct {
	Bruto      []byte                    // exatamente o que chegou (para anomalias)
	RecebidoEm time.Time                 // relógio no momento da receção
	Evento     *mensagens.EventoValidado // preenchido pelo validador
}

// fatorListas é o multiplicador do limite de tamanho para corpos com uma lista de objetos.
const fatorListas = 100

var (
	errCanalCheio = errors.New("canal cheio")
	errFechado    = errors.New("receção fechada")
)

// Rececao recebe eventos por HTTP e UDP e põe-nos no canal de entrada da cadeia.
// Não espera pelo Kafka: responde logo que o item está no canal.
type Rececao struct {
	mu         sync.RWMutex // protege fechado e o envio: nunca se envia depois de fechar o canal
	canal      chan Item
	fechado    bool
	tamanhoMax int
	rel        relogio.Relogio

	recebidosHTTP *metricas.Contador
	recebidosUDP  *metricas.Contador
	rejeitadosTam *metricas.Contador
	canalCheio    *metricas.Contador
	log           *slog.Logger
}

// novaRececao cria a receção sobre o canal de entrada. Os contadores vão para o registo de métricas do serviço.
func novaRececao(canal chan Item, tamanhoMax int, rel relogio.Relogio, reg *metricas.Registo, log *slog.Logger) *Rececao {
	return &Rececao{
		canal:         canal,
		tamanhoMax:    tamanhoMax,
		rel:           rel,
		recebidosHTTP: reg.Contador("recebidos_http"),
		recebidosUDP:  reg.Contador("recebidos_udp"),
		rejeitadosTam: reg.Contador("rejeitados_tamanho"),
		canalCheio:    reg.Contador("canal_cheio"),
		log:           log,
	}
}

// enviar põe o item no canal sem bloquear. Devolve errCanalCheio se o canal estiver cheio.
func (r *Rececao) enviar(it Item) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.fechado {
		return errFechado
	}
	select {
	case r.canal <- it:
		return nil
	default:
		return errCanalCheio
	}
}

// Fechar deixa de aceitar itens e fecha o canal, para a cadeia poder esvaziar-se.
// Espera pelos envios em curso (o RLock de enviar).
func (r *Rececao) Fechar() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.fechado {
		r.fechado = true
		close(r.canal)
	}
}

// Handler serve POST /eventos.
func (r *Rececao) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /eventos", r.postEventos)
	return mux
}

// postEventos aceita um objeto JSON ou uma lista de objetos. Um corpo que não é JSON não é recusado aqui:
// segue como item, e o validador produz a anomalia JSON_INVALIDO.
func (r *Rececao) postEventos(w http.ResponseWriter, req *http.Request) {
	corpo, err := io.ReadAll(http.MaxBytesReader(w, req.Body, int64(r.tamanhoMax)*fatorListas))
	if err != nil {
		var grande *http.MaxBytesError
		if errors.As(err, &grande) {
			r.rejeitadosTam.Inc()
			http.Error(w, "corpo acima do limite", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "não foi possível ler o corpo", http.StatusBadRequest)
		return
	}

	itens, lista := separar(corpo)
	if !lista && len(corpo) > r.tamanhoMax {
		r.rejeitadosTam.Inc()
		http.Error(w, "objeto acima do limite", http.StatusRequestEntityTooLarge)
		return
	}

	agora := r.rel.Agora()
	aceites := 0
	for _, b := range itens {
		err := r.enviar(Item{Bruto: b, RecebidoEm: agora})
		if err != nil {
			r.canalCheio.Inc() // backpressure: o emissor repete mais tarde
			w.Header().Set("Retry-After", "1")
			http.Error(w, "receção cheia; tentar de novo", http.StatusServiceUnavailable)
			r.recebidosHTTP.Somar(int64(aceites))
			return
		}
		aceites++
	}
	r.recebidosHTTP.Somar(int64(aceites))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(map[string]int{"aceites": aceites})
}

// separar devolve os itens de um corpo: os elementos de uma lista, ou o corpo inteiro. Uma lista inválida
// conta como um item só, para que o validador a marque como JSON_INVALIDO.
func separar(corpo []byte) (itens [][]byte, lista bool) {
	t := bytes.TrimSpace(corpo)
	if len(t) > 0 && t[0] == '[' {
		var elementos []json.RawMessage
		if json.Unmarshal(t, &elementos) == nil {
			itens = make([][]byte, len(elementos))
			for i, e := range elementos {
				itens[i] = e
			}
			return itens, true
		}
	}
	return [][]byte{corpo}, false
}

// OuvirUDP lê datagramas até a ligação ser fechada. Cada datagrama é um objeto JSON. Acima do limite é descartado
// e contado. Sem backpressure (UDP): se o canal estiver cheio, o datagrama é contado e perdido.
func (r *Rececao) OuvirUDP(conn net.PacketConn) {
	buf := make([]byte, r.tamanhoMax+1) // um byte a mais para ver se o datagrama passa do limite
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if n > r.tamanhoMax {
			r.rejeitadosTam.Inc()
			continue
		}
		bruto := append([]byte(nil), buf[:n]...)
		err = r.enviar(Item{Bruto: bruto, RecebidoEm: r.rel.Agora()})
		switch {
		case errors.Is(err, errFechado):
			return
		case err != nil:
			r.canalCheio.Inc()
		default:
			r.recebidosUDP.Inc()
		}
	}
}

// tempoDeParagem é o prazo de cada etapa da paragem (receção, canais, produtor).
const tempoDeParagem = 5 * time.Second
