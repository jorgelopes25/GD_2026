package main

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Janela por omissão de GET /escalas: de uma hora atrás a 24 h à frente.
const (
	janelaAtras   = time.Hour
	janelaAFrente = 24 * time.Hour
)

// Estado forçado à mão por POST /controlo/escalas.
const (
	forcadoAutomatico   int32 = iota // segue o cenário
	forcadoDisponivel                // responde sempre, mesmo dentro de um intervalo de indisponibilidade
	forcadoIndisponivel              // responde 503 sempre
)

// servicoEscala é um serviço na resposta de GET /escalas. É o formato HTTP do sistema de escalas, não uma mensagem Kafka.
type servicoEscala struct {
	ServicoID       string  `json:"servico_id"`
	ViaturaID       string  `json:"viatura_id"`
	TipoViatura     string  `json:"tipo_viatura"`
	ComprimentoM    float64 `json:"comprimento_m"`
	EspacoPreferido *string `json:"espaco_preferido"`
	ChegadaPrevista string  `json:"chegada_prevista"`
	PartidaPrevista string  `json:"partida_prevista"`
}

// respostaEscalas é o corpo de GET /escalas.
type respostaEscalas struct {
	GeradoEm string          `json:"gerado_em"`
	Servicos []servicoEscala `json:"servicos"`
}

// servidorEscalas serve a escala prevista e pode simular a sua indisponibilidade.
//
// Os instantes da escala são T0 + offset/velocidade (T09). A indisponibilidade do cenário é relativa a T0 e
// compara-se com o tempo simulado (T0 + tempo real decorrido × velocidade).
type servidorEscalas struct {
	plano        *Plano
	rel          relogio.Relogio
	inicioReal   time.Time
	velocidade   float64
	indisponivel []dadosref.Intervalo
	forcado      atomic.Int32
	cont         *Contadores
}

// novoServidorEscalas prepara o servidor. inicioReal é o instante real em que a simulação arranca.
func novoServidorEscalas(p *Plano, rel relogio.Relogio, inicioReal time.Time, velocidade float64,
	indisponivel []dadosref.Intervalo, cont *Contadores) *servidorEscalas {
	return &servidorEscalas{plano: p, rel: rel, inicioReal: inicioReal, velocidade: velocidade,
		indisponivel: indisponivel, cont: cont}
}

// tempoSimulado devolve o instante simulado correspondente ao instante real agora.
func (s *servidorEscalas) tempoSimulado(agora time.Time) time.Time {
	return s.plano.T0.Add(time.Duration(float64(agora.Sub(s.inicioReal)) * s.velocidade))
}

// instanteEscala converte um instante simulado (T0 + offset) no instante da escala (T0 + offset/velocidade).
func (s *servidorEscalas) instanteEscala(simulado time.Time) time.Time {
	return s.plano.T0.Add(time.Duration(float64(simulado.Sub(s.plano.T0)) / s.velocidade))
}

// disponivel diz se a API responde neste instante real: primeiro o que foi forçado à mão, depois o cenário.
func (s *servidorEscalas) disponivel(agora time.Time) bool {
	switch s.forcado.Load() {
	case forcadoDisponivel:
		return true
	case forcadoIndisponivel:
		return false
	}
	offset := s.tempoSimulado(agora).Sub(s.plano.T0)
	for _, iv := range s.indisponivel {
		if offset >= iv.Desde.T() && offset < iv.Ate.T() {
			return false
		}
	}
	return true
}

// servicos devolve os serviços com chegada escala em [desde, ate), por chegada e depois por ID.
// A partida é a prevista, sem o atraso: o atraso é o que o mundo faz e o gémeo não sabe.
func (s *servidorEscalas) servicos(desde, ate time.Time) []servicoEscala {
	out := []servicoEscala{}
	for _, p := range s.plano.Servicos {
		chegada := s.instanteEscala(p.ChegadaPrevista)
		if chegada.Before(desde) || !chegada.Before(ate) {
			continue
		}
		e := servicoEscala{ServicoID: p.ServicoID, ViaturaID: "V-" + p.ServicoID, TipoViatura: string(p.TipoViatura),
			ComprimentoM: p.ComprimentoM, ChegadaPrevista: formatarInstante(chegada),
			PartidaPrevista: formatarInstante(s.instanteEscala(p.PartidaPrevista))}
		if p.EspacoPreferido != "" {
			ep := p.EspacoPreferido
			e.EspacoPreferido = &ep
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ChegadaPrevista != out[j].ChegadaPrevista {
			return out[i].ChegadaPrevista < out[j].ChegadaPrevista // RFC 3339 em UTC com ms ordena-se como texto
		}
		return out[i].ServicoID < out[j].ServicoID
	})
	return out
}

// intervalo lê desde e ate dos parâmetros; sem eles, a janela por omissão em torno de agora.
func intervalo(r *http.Request, agora time.Time) (desde, ate time.Time, erro string) {
	desde, ate = agora.Add(-janelaAtras), agora.Add(janelaAFrente)
	var err error
	if v := r.URL.Query().Get("desde"); v != "" {
		if desde, err = time.Parse(time.RFC3339, v); err != nil {
			return desde, ate, "desde: RFC 3339 esperado"
		}
	}
	if v := r.URL.Query().Get("ate"); v != "" {
		if ate, err = time.Parse(time.RFC3339, v); err != nil {
			return desde, ate, "ate: RFC 3339 esperado"
		}
	}
	return desde, ate, ""
}

// formatarInstante usa RFC 3339 em UTC com milissegundos, como o resto do projeto.
func formatarInstante(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z07:00")
}

// novoMuxEscalas serve GET /escalas, GET /escalas.csv, POST /controlo/escalas e GET /estado.
func novoMuxEscalas(s *servidorEscalas) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /escalas", func(w http.ResponseWriter, r *http.Request) {
		agora := s.rel.Agora()
		if !s.disponivel(agora) {
			http.Error(w, "escalas indisponíveis", http.StatusServiceUnavailable)
			return
		}
		desde, ate, erro := intervalo(r, agora)
		if erro != "" {
			http.Error(w, erro, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(respostaEscalas{GeradoEm: formatarInstante(agora), Servicos: s.servicos(desde, ate)})
	})
	mux.HandleFunc("GET /escalas.csv", func(w http.ResponseWriter, r *http.Request) {
		agora := s.rel.Agora()
		if !s.disponivel(agora) {
			http.Error(w, "escalas indisponíveis", http.StatusServiceUnavailable)
			return
		}
		desde, ate, erro := intervalo(r, agora)
		if erro != "" {
			http.Error(w, erro, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		escreverCSV(w, s.servicos(desde, ate))
	})
	mux.HandleFunc("POST /controlo/escalas", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("disponivel") {
		case "true":
			s.forcado.Store(forcadoDisponivel)
		case "false":
			s.forcado.Store(forcadoIndisponivel)
		default:
			http.Error(w, "disponivel=true ou disponivel=false", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]bool{"disponivel": s.disponivel(s.rel.Agora())})
	})
	mux.HandleFunc("GET /estado", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.cont.Instantaneo())
	})
	return mux
}

// cabecalhoCSV são as colunas de GET /escalas.csv (as mesmas do JSON, por ordem).
var cabecalhoCSV = []string{"servico_id", "viatura_id", "tipo_viatura", "comprimento_m", "espaco_preferido",
	"chegada_prevista", "partida_prevista"}

// escreverCSV escreve os serviços em CSV, com cabeçalho. espaco_preferido fica vazio quando não existe.
func escreverCSV(w http.ResponseWriter, servicos []servicoEscala) {
	cw := csv.NewWriter(w)
	cw.Write(cabecalhoCSV)
	for _, s := range servicos {
		ep := ""
		if s.EspacoPreferido != nil {
			ep = *s.EspacoPreferido
		}
		cw.Write([]string{s.ServicoID, s.ViaturaID, s.TipoViatura, strconv.FormatFloat(s.ComprimentoM, 'f', -1, 64),
			ep, s.ChegadaPrevista, s.PartidaPrevista})
	}
	cw.Flush()
}
