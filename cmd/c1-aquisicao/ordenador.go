package main

import (
	"container/heap"
	"context"
	"log/slog"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Ordenador ordena eventos por espaço com uma janela de reordenação.
type Ordenador struct {
	janela       time.Duration
	rel          relogio.Relogio
	buffer       map[string]*filaEventos       // espaço_id → fila ordenada
	ultimoVisto  map[string]time.Time          // espaço_id → timestamp do último publicado
	ultimoID     map[string]string             // espaço_id → evento_id do último publicado (desempate)
	log          *slog.Logger
}

// filaEventos é um heap de eventos ordenados por (timestamp, evento_id).
type filaEventos struct {
	items []itemEventoOrd
}

type itemEventoOrd struct {
	evento *mensagens.EventoValidado
	it     Item
}

func (f *filaEventos) Len() int { return len(f.items) }
func (f *filaEventos) Less(i, j int) bool {
	ti := f.items[i].evento.Timestamp
	tj := f.items[j].evento.Timestamp
	if ti.Equal(tj) {
		return f.items[i].evento.EventoID < f.items[j].evento.EventoID
	}
	return ti.Before(tj)
}
func (f *filaEventos) Swap(i, j int)      { f.items[i], f.items[j] = f.items[j], f.items[i] }
func (f *filaEventos) Push(x interface{}) { f.items = append(f.items, x.(itemEventoOrd)) }
func (f *filaEventos) Pop() interface{} {
	old := f.items
	n := len(old)
	x := old[n-1]
	f.items = old[:n-1]
	return x
}

// NovoOrdenador cria um novo ordenador com a janela de reordenação.
func NovoOrdenador(janela time.Duration, rel relogio.Relogio, log *slog.Logger) *Ordenador {
	return &Ordenador{
		janela:      janela,
		rel:         rel,
		buffer:      make(map[string]*filaEventos),
		ultimoVisto: make(map[string]time.Time),
		ultimoID:    make(map[string]string),
		log:         log,
	}
}

// Adicionar guarda o evento no buffer do seu espaço. Se for atrasado (timestamp < último publicado), devolve anomalia.
func (o *Ordenador) Adicionar(ev *mensagens.EventoValidado, it Item) *mensagens.Anomalia {
	espaco := ev.EspacoID

	// Verificar se é mais antigo do que o último publicado (atrasado).
	if ultimo, existe := o.ultimoVisto[espaco]; existe {
		if ev.Timestamp.Before(ultimo) || (ev.Timestamp.Equal(ultimo) && ev.EventoID <= o.ultimoID[espaco]) {
			agora := o.rel.Agora()
			anom := &mensagens.Anomalia{
				AnomaliaID:      mensagens.NovoID(agora),
				Motivo:          mensagens.MotivoForaDeSequencia,
				Detalhe:         "evento atrasado; já foi publicado um mais recente para este espaço",
				Origem:          origemC1,
				EventoID:        &ev.EventoID,
				FonteID:         &ev.FonteID,
				EspacoID:        &ev.EspacoID,
				PayloadOriginal: it.Bruto,
				DetetadoEm:      agora,
			}
			return anom
		}
	}

	// Adicionar à fila do espaço.
	if _, existe := o.buffer[espaco]; !existe {
		o.buffer[espaco] = &filaEventos{}
	}
	heap.Push(o.buffer[espaco], itemEventoOrd{ev, it})
	return nil
}

// Libertar devolve eventos com recebido_em <= agora - janela, ordenados por timestamp e evento_id.
func (o *Ordenador) Libertar(agora time.Time) []Item {
	limite := agora.Add(-o.janela)
	resultado := []Item{}

	for espaco, fila := range o.buffer {
		for fila.Len() > 0 {
			item := fila.items[0]
			// Se o evento foi recebido há mais de `janela`, pode ser libertado.
			if item.it.RecebidoEm.After(limite) {
				break
			}

			heap.Pop(fila)
			resultado = append(resultado, item.it)

			// Atualizar o último publicado.
			o.ultimoVisto[espaco] = item.evento.Timestamp
			o.ultimoID[espaco] = item.evento.EventoID
		}
	}

	// Ordenar os itens finais por (espaço, timestamp, evento_id) para garantir ordem determinista.
	sort.Slice(resultado, func(i, j int) bool {
		ei := resultado[i].Evento
		ej := resultado[j].Evento
		if ei == nil || ej == nil {
			return false
		}
		if ei.EspacoID != ej.EspacoID {
			return ei.EspacoID < ej.EspacoID
		}
		if !ei.Timestamp.Equal(ej.Timestamp) {
			return ei.Timestamp.Before(ej.Timestamp)
		}
		return ei.EventoID < ej.EventoID
	})

	return resultado
}

// LibertarTudo devolve todos os eventos do buffer, sem esperar pela janela.
func (o *Ordenador) LibertarTudo() []Item {
	resultado := []Item{}

	for _, fila := range o.buffer {
		for fila.Len() > 0 {
			item := heap.Pop(fila).(itemEventoOrd)
			resultado = append(resultado, item.it)
		}
	}

	// Ordenar pelos critérios.
	sort.Slice(resultado, func(i, j int) bool {
		ei := resultado[i].Evento
		ej := resultado[j].Evento
		if ei == nil || ej == nil {
			return false
		}
		if ei.EspacoID != ej.EspacoID {
			return ei.EspacoID < ej.EspacoID
		}
		if !ei.Timestamp.Equal(ej.Timestamp) {
			return ei.Timestamp.Before(ej.Timestamp)
		}
		return ei.EventoID < ej.EventoID
	})

	return resultado
}

func (o *Ordenador) Nome() string { return "ordenador" }

func (o *Ordenador) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia) {
	// Ticker para libertar eventos a cada janela/4.
	ticker := time.NewTicker(o.janela / 4)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			// Na paragem, libertar tudo.
			for _, it := range o.LibertarTudo() {
				if !enviarItem(ctx, saida, it) {
					return
				}
			}
			return

		case <-ticker.C:
			// Libertar eventos que já passaram a janela.
			agora := o.rel.Agora()
			for _, it := range o.Libertar(agora) {
				if !enviarItem(ctx, saida, it) {
					return
				}
			}

		case it, ok := <-entrada:
			if !ok {
				// Entrada fechada; libertar tudo antes de sair.
				for _, item := range o.LibertarTudo() {
					if !enviarItem(ctx, saida, item) {
						return
					}
				}
				return
			}

			if it.Evento != nil {
				anom := o.Adicionar(it.Evento, it)
				if anom != nil {
					select {
					case <-ctx.Done():
						return
					case anomalias <- *anom:
					}
					continue
				}
			}
		}
	}
}
