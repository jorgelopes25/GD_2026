package main

import (
	"context"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Publicador publica mensagens no Kafka. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// topicosPermitidos: a simulação só publica resultados e respostas ao Gestor, nunca estado nem alocações (RNF10, D6).
var topicosPermitidos = map[string]bool{
	mensagens.TopicoSimulacaoResultados: true,
	mensagens.TopicoRespostasGestor:     true,
}

// produtorRestrito recusa qualquer tópico fora de topicosPermitidos. É o único produtor que o código do C7 usa; as
// respostas ao Gestor saem pelo internal/gestor, que só publica em respostas-gestor.
type produtorRestrito struct{ dentro Publicador }

// Publicar publica se o tópico for permitido; senão devolve erro sem falar com o broker.
func (p produtorRestrito) Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	if !topicosPermitidos[topico] {
		return mensagens.Envelope{}, fmt.Errorf("a simulação não pode publicar em %s (RNF10)", topico)
	}
	return p.dentro.Publicar(ctx, topico, chave, tipo, payload, opcoes...)
}
