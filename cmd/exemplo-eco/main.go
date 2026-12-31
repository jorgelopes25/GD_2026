// exemplo-eco é um serviço de demonstração e serve de modelo para os outros serviços.
// Consome comandos-gestor com o grupo exemplo-eco e responde em respostas-gestor com sucesso.
//
// Exemplo; não entra no Compose.
//
//	PORTA_SAUDE=8000 go run ./cmd/exemplo-eco
//	curl -s localhost:8000/saude
//	curl -s localhost:8000/metricas
package main

import (
	"context"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("exemplo-eco", func(ctx context.Context, b *servico.Base) error {
		kcfg := kafka.Config{
			Brokers:    b.Cfg.KafkaBrokers,
			Origem:     b.Cfg.Servico,
			Utilizador: kafka.UtilizadorAdmin, // é só um exemplo: não tem utilizador nem ACL próprios
			Instancia:  b.Cfg.Instancia,
			Log:        b.Log,
			Relogio:    b.Relogio,
		}
		prod, err := kafka.NovoProdutor(kcfg)
		if err != nil {
			return err
		}
		defer prod.Fechar()

		cons, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoComandosGestor}, kafka.ComGrupo("exemplo-eco"))
		if err != nil {
			return err
		}
		defer cons.Fechar()

		recebidos := b.Metricas.Contador("comandos_recebidos")
		b.MarcarPronto()

		return cons.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
			recebidos.Inc()
			b.Log.Info("comando recebido", "topico", m.Topico, "tipo", m.Envelope.Tipo,
				"correlacao_id", m.Envelope.CorrelacaoID, "chave", m.Chave)

			_, err := prod.Publicar(ctx, mensagens.TopicoRespostasGestor,
				mensagens.ChaveResposta(m.Envelope.Origem, m.Envelope.Instancia),
				mensagens.TipoRespostaGestor,
				mensagens.RespostaGestor{Sucesso: true, Codigo: mensagens.CodigoOK},
				kafka.ComCorrelacao(m.Envelope.CorrelacaoID))
			return err
		})
	})
}
