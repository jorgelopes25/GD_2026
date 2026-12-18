package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// capacidadeSubscritor é o tamanho do canal de cada cliente SSE. Um cliente que não acompanha é desligado.
const capacidadeSubscritor = 256

// intervaloPing é o intervalo dos comentários de manutenção da ligação SSE.
const intervaloPing = 15 * time.Second

// Evento é uma alteração de projeção a enviar ao browser.
type Evento struct {
	Tipo  string
	Dados json.RawMessage
}

// Difusor reparte as alterações de projeção por todos os clientes SSE ligados.
type Difusor struct {
	mu   sync.Mutex
	subs map[chan Evento]struct{}
}

// NovoDifusor cria um difusor sem subscritores.
func NovoDifusor() *Difusor {
	return &Difusor{subs: map[chan Evento]struct{}{}}
}

// Subscrever devolve o canal de eventos e a função que cancela a subscrição.
func (d *Difusor) Subscrever() (<-chan Evento, func()) {
	ch := make(chan Evento, capacidadeSubscritor)
	d.mu.Lock()
	d.subs[ch] = struct{}{}
	d.mu.Unlock()
	cancelar := func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if _, ok := d.subs[ch]; ok {
			delete(d.subs, ch)
			close(ch)
		}
	}
	return ch, cancelar
}

// Publicar envia o evento a todos. Um cliente com o canal cheio é desligado (não se bloqueia o resto).
func (d *Difusor) Publicar(tipo string, dados any) {
	b, err := json.Marshal(dados)
	if err != nil {
		return
	}
	ev := Evento{Tipo: tipo, Dados: b}
	d.mu.Lock()
	defer d.mu.Unlock()
	for ch := range d.subs {
		select {
		case ch <- ev:
		default:
			delete(d.subs, ch)
			close(ch)
		}
	}
}

// Subscritores devolve quantos clientes estão ligados (para testes e métricas).
func (d *Difusor) Subscritores() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.subs)
}

// stream serve GET /api/stream: text/event-stream com event: <tipo> e data: <json>, e um comentário de ping
// periódico. Quando o difusor fecha o canal (cliente lento), a ligação termina.
func (dep *Dependencias) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		escreverErro(w, http.StatusInternalServerError, "ERRO_INTERNO", "streaming não suportado")
		return
	}
	ch, cancelar := dep.Difusor.Subscrever()
	defer cancelar()
	ping := dep.Relogio.NovoTicker(intervaloPing)
	defer ping.Parar()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, aberto := <-ch:
			if !aberto {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Tipo, ev.Dados)
			fl.Flush()
		case <-ping.C():
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
