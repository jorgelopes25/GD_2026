package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// portaUDP é a porta do C1 para eventos JSON por UDP (secção 6 do contexto).
const portaUDP = "9000"

// Tentativas e intervalo do envio HTTP.
const (
	tentativasHTTP  = 3
	intervaloHTTP   = 200 * time.Millisecond
	timeoutHTTP     = 2 * time.Second
	erroEsgotamento = "envio esgotado depois das tentativas"
)

// resultadoEnvio diz o que o destino fez com a mensagem.
type resultadoEnvio int

const (
	resultadoEntregue resultadoEnvio = iota
	// resultadoRecusado: o C1 respondeu 4xx. É o esperado para os eventos inválidos, por isso não se repete.
	resultadoRecusado
)

// Transporte é o caminho até ao C1: HTTP, UDP ou ficheiro.
type Transporte interface {
	// Enviar devolve erro só quando a mensagem não pôde ser entregue (depois das tentativas).
	Enviar(ctx context.Context, m Mensagem) (resultadoEnvio, error)
	Fechar() error
}

// Contadores mantém o que o GET /estado e o resumo mostram. É seguro entre goroutines.
type Contadores struct {
	mu        sync.Mutex
	enviados  int
	recusados int
	erros     int
	porTipo   map[string]int
	falhas    map[string]int
}

// NovosContadores cria contadores vazios.
func NovosContadores() *Contadores {
	return &Contadores{porTipo: map[string]int{}, falhas: map[string]int{}}
}

func (c *Contadores) registar(m Mensagem, r resultadoEnvio, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case err != nil:
		c.erros++
		return
	case r == resultadoRecusado:
		c.recusados++
	default:
		c.enviados++
	}
	c.porTipo[string(m.Evento.TipoEvento)]++
	for _, f := range m.Falhas {
		c.falhas[f]++
	}
}

// Instantaneo devolve uma cópia dos contadores, pronta para JSON.
func (c *Contadores) Instantaneo() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	porTipo := make(map[string]int, len(c.porTipo))
	for k, v := range c.porTipo {
		porTipo[k] = v
	}
	falhas := make(map[string]int, len(c.falhas))
	for k, v := range c.falhas {
		falhas[k] = v
	}
	return map[string]any{
		"enviados":  c.enviados,
		"recusados": c.recusados,
		"erros":     c.erros,
		"por_tipo":  porTipo,
		"falhas":    falhas,
	}
}

// httpTransporte faz POST {destino}/eventos com um evento por pedido.
type httpTransporte struct {
	url     string
	cliente *http.Client
	log     *slog.Logger
}

// novoHTTP cria o transporte HTTP para o destino (URL base do C1).
func novoHTTP(destino string, log *slog.Logger) *httpTransporte {
	return &httpTransporte{url: destino + "/eventos", cliente: &http.Client{Timeout: timeoutHTTP}, log: log}
}

func (t *httpTransporte) Enviar(ctx context.Context, m Mensagem) (resultadoEnvio, error) {
	var ultimo error
	for i := 1; i <= tentativasHTTP; i++ {
		if i > 1 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(intervaloHTTP):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(m.Corpo))
		if err != nil {
			return 0, fmt.Errorf("pedido ao C1: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := t.cliente.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			ultimo = err
			t.log.Warn("envio HTTP falhou; a repetir", "evento_id", m.Evento.EventoID, "tentativa", i, "erro", err)
			continue
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		switch {
		case resp.StatusCode < 300:
			return resultadoEntregue, nil
		case resp.StatusCode < 500:
			return resultadoRecusado, nil
		default:
			ultimo = fmt.Errorf("estado HTTP %d", resp.StatusCode)
			t.log.Warn("C1 respondeu com erro; a repetir", "evento_id", m.Evento.EventoID, "tentativa", i, "estado", resp.StatusCode)
		}
	}
	return 0, fmt.Errorf("%s: %w", erroEsgotamento, ultimo)
}

func (t *httpTransporte) Fechar() error { return nil }

// udpTransporte envia um datagrama JSON por evento.
type udpTransporte struct {
	conn net.Conn
}

// novoUDP abre o envio para o host do destino na porta 9000.
func novoUDP(destino string) (*udpTransporte, error) {
	u, err := url.Parse(destino)
	if err != nil {
		return nil, fmt.Errorf("destino %q inválido: %w", destino, err)
	}
	conn, err := net.Dial("udp", net.JoinHostPort(u.Hostname(), portaUDP))
	if err != nil {
		return nil, fmt.Errorf("abrir UDP para %s: %w", u.Hostname(), err)
	}
	return &udpTransporte{conn: conn}, nil
}

func (t *udpTransporte) Enviar(_ context.Context, m Mensagem) (resultadoEnvio, error) {
	if _, err := t.conn.Write(m.Corpo); err != nil {
		return 0, fmt.Errorf("enviar datagrama: %w", err)
	}
	return resultadoEntregue, nil
}

func (t *udpTransporte) Fechar() error { return t.conn.Close() }

// ficheiroTransporte escreve uma linha JSON por mensagem, com o instante de envio previsto.
type ficheiroTransporte struct {
	f *os.File
	w *bufio.Writer
}

// linhaFicheiro é uma linha do ficheiro de saída. O corpo vai como JSON quando é válido, e como texto quando não é.
type linhaFicheiro struct {
	EnviarEm    string          `json:"enviar_em"`
	Evento      json.RawMessage `json:"evento,omitempty"`
	EventoBruto *string         `json:"evento_bruto,omitempty"`
	Falhas      []string        `json:"falhas,omitempty"`
}

// novoFicheiro cria (ou trunca) o ficheiro de saída.
func novoFicheiro(caminho string) (*ficheiroTransporte, error) {
	f, err := os.Create(caminho)
	if err != nil {
		return nil, fmt.Errorf("criar %s: %w", caminho, err)
	}
	return &ficheiroTransporte{f: f, w: bufio.NewWriter(f)}, nil
}

func (t *ficheiroTransporte) Enviar(_ context.Context, m Mensagem) (resultadoEnvio, error) {
	l := linhaFicheiro{EnviarEm: m.Envio.UTC().Format(time.RFC3339Nano), Falhas: m.Falhas}
	if json.Valid(m.Corpo) {
		l.Evento = m.Corpo
	} else {
		s := string(m.Corpo)
		l.EventoBruto = &s
	}
	linha, err := json.Marshal(l)
	if err != nil {
		return 0, fmt.Errorf("serializar linha: %w", err)
	}
	if _, err := t.w.Write(append(linha, '\n')); err != nil {
		return 0, fmt.Errorf("escrever linha: %w", err)
	}
	return resultadoEntregue, nil
}

func (t *ficheiroTransporte) Fechar() error {
	if err := t.w.Flush(); err != nil {
		t.f.Close()
		return fmt.Errorf("escrever ficheiro: %w", err)
	}
	return t.f.Close()
}

// enviarTudo envia as mensagens por ordem de envio. Com sem = false, espera pelo relógio: o instante simulado
// T0+offset corresponde a inicioReal + offset/velocidade. Com sem = true, envia tudo de imediato.
func enviarTudo(ctx context.Context, p *Plano, tr Transporte, rel relogio.Relogio, velocidade float64, sem bool,
	log *slog.Logger, cont *Contadores) error {
	inicioReal := rel.Agora()
	alvo := func(simulado time.Time) time.Time {
		return inicioReal.Add(time.Duration(float64(simulado.Sub(p.T0)) / velocidade))
	}
	for _, m := range p.Mensagens {
		if !sem {
			if err := esperarAte(ctx, rel, alvo(m.Envio)); err != nil {
				return err
			}
		}
		r, err := tr.Enviar(ctx, m)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			log.Error("mensagem não entregue", "evento_id", m.Evento.EventoID, "erro", err)
		}
		cont.registar(m, r, err)
	}
	if !sem {
		// Termina ao fim do cenário, não à última mensagem.
		return esperarAte(ctx, rel, alvo(p.Fim))
	}
	return nil
}

// esperarAte espera até ao instante alvo segundo o relógio; não espera se já passou.
func esperarAte(ctx context.Context, rel relogio.Relogio, alvo time.Time) error {
	espera := alvo.Sub(rel.Agora())
	if espera <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-rel.Apos(espera):
		return nil
	}
}
