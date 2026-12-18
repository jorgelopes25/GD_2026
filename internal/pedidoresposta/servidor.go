package pedidoresposta

import (
	"context"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Tratador processa um pedido e devolve o payload da resposta. A resposta é sempre publicada; os erros de negócio
// (não encontrado, conflito, etc.) vão dentro do payload, não como erro do tratador.
type Tratador func(ctx context.Context, pedido mensagens.Envelope) (payloadResposta any)

// Servir consome os pedidos num grupo e responde em topicoRespostas, com chave ChaveResposta(origem, instancia) do
// pedido e o correlacao_id do pedido. Processa as mensagens por ordem de chegada, uma a uma: a ordem por chave
// mantém-se. Se a publicação da resposta falhar, a mensagem repete-se (a operação deve ser idempotente).
// Devolve quando ctx termina.
func Servir(ctx context.Context, cfg kafka.Config, grupo, topicoPedidos, topicoRespostas, tipoResposta string, t Tratador) error {
	prod, err := kafka.NovoProdutor(cfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	cons, err := kafka.NovoConsumidor(cfg, []string{topicoPedidos}, kafka.ComGrupo(grupo))
	if err != nil {
		return err
	}
	defer cons.Fechar()

	err = cons.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
		pedido := m.Envelope
		payload := t(ctx, pedido)
		if _, err := prod.Publicar(ctx, topicoRespostas, mensagens.ChaveResposta(pedido.Origem, pedido.Instancia),
			tipoResposta, payload, kafka.ComCorrelacao(pedido.CorrelacaoID)); err != nil {
			return fmt.Errorf("publicar resposta ao pedido %s: %w", pedido.CorrelacaoID, err)
		}
		return nil
	})
	return err
}
