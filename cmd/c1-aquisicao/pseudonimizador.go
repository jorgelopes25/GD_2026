package main

import (
	"context"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
)

// Pseudonimizador troca o viatura_id pelo pseudónimo (RNF05). Fica logo a seguir ao Validador, para que nada
// depois dele, incluindo o tópico eventos-validados, veja o valor em claro. O conteúdo original das anomalias
// (Item.Bruto) é limpo à saída, no Publicador, porque também há anomalias anteriores a este filtro.
type Pseudonimizador struct {
	Segredo []byte
}

func (p *Pseudonimizador) Nome() string { return "pseudonimizador" }

func (p *Pseudonimizador) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, _ chan<- mensagens.Anomalia) {
	for {
		it, ok := recebe(ctx, entrada)
		if !ok {
			return
		}
		if it.Evento != nil {
			it.Evento.ViaturaID = privacidade.Pseudonimizar(p.Segredo, it.Evento.ViaturaID)
		}
		if !enviarItem(ctx, saida, it) {
			return
		}
	}
}
