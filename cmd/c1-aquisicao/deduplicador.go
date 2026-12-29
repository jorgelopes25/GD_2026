package main

import (
	"container/heap"
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Deduplicador descarta eventos repetidos. Regista evento_id com TTL e devolve true se já foi visto.
type Deduplicador struct {
	ttl    time.Duration
	max    int
	rel    relogio.Relogio
	reg    *metricas.Registo
	vistos map[string]time.Time // evento_id → expira_em
	fila   *filaExpiracao       // heap para remover entradas antigas
	log    *slog.Logger
}

// filaExpiracao é um heap de eventos ordenados por expira_em.
type filaExpiracao struct {
	items []itemExpiracao
}

type itemExpiracao struct {
	eventoID string
	expiraEm time.Time
}

func (f *filaExpiracao) Len() int           { return len(f.items) }
func (f *filaExpiracao) Less(i, j int) bool { return f.items[i].expiraEm.Before(f.items[j].expiraEm) }
func (f *filaExpiracao) Swap(i, j int)      { f.items[i], f.items[j] = f.items[j], f.items[i] }
func (f *filaExpiracao) Push(x interface{}) { f.items = append(f.items, x.(itemExpiracao)) }
func (f *filaExpiracao) Pop() interface{} {
	old := f.items
	n := len(old)
	x := old[n-1]
	f.items = old[:n-1]
	return x
}

// NovoDeduplicador cria um novo deduplicador com TTL e limite máximo.
func NovoDeduplicador(ttl time.Duration, max int, rel relogio.Relogio, reg *metricas.Registo, log *slog.Logger) *Deduplicador {
	return &Deduplicador{
		ttl:    ttl,
		max:    max,
		rel:    rel,
		reg:    reg,
		vistos: make(map[string]time.Time),
		fila:   &filaExpiracao{},
		log:    log,
	}
}

// Visto retorna true se o evento_id foi visto dentro do TTL e marca como visto se não.
func (d *Deduplicador) Visto(eventoID string) bool {
	agora := d.rel.Agora()
	if exp, existe := d.vistos[eventoID]; existe && agora.Before(exp) {
		return true
	}

	// Remover expirados
	for d.fila.Len() > 0 {
		item := d.fila.items[0]
		if agora.Before(item.expiraEm) {
			break
		}
		heap.Pop(d.fila)
		delete(d.vistos, item.eventoID)
	}

	// Se já no limite máximo, remover o mais antigo (expira_em mais próximo).
	if len(d.vistos) >= d.max && d.fila.Len() > 0 {
		item := heap.Pop(d.fila).(itemExpiracao)
		delete(d.vistos, item.eventoID)
	}

	// Registar o novo
	expiraEm := agora.Add(d.ttl)
	d.vistos[eventoID] = expiraEm
	heap.Push(d.fila, itemExpiracao{eventoID, expiraEm})

	return false
}

func (d *Deduplicador) Nome() string { return "deduplicador" }

func (d *Deduplicador) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia) {
	for {
		it, ok := recebe(ctx, entrada)
		if !ok {
			return
		}

		if it.Evento != nil && d.Visto(it.Evento.EventoID) {
			// Duplicado: não segue na cadeia, mas publica anomalia.
			d.reg.Contador("rejeitados_" + strings.ToLower(string(mensagens.MotivoDuplicado))).Inc()
			d.reg.Contador("duplicados").Inc()
			agora := d.rel.Agora()
			anom := &mensagens.Anomalia{
				AnomaliaID:      mensagens.NovoID(agora),
				Motivo:          mensagens.MotivoDuplicado,
				Detalhe:         "evento já processado recentemente",
				Origem:          origemC1,
				EventoID:        &it.Evento.EventoID,
				FonteID:         &it.Evento.FonteID,
				EspacoID:        &it.Evento.EspacoID,
				PayloadOriginal: it.Bruto,
				DetetadoEm:      agora,
			}
			select {
			case <-ctx.Done():
				return
			case anomalias <- *anom:
			}
			continue
		}

		// Não é duplicado; passa adiante.
		if !enviarItem(ctx, saida, it) {
			return
		}
	}
}
