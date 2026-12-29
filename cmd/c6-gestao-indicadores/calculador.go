package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// chaveBDIndicadores é a chave de ordenação dos lotes de indicadores no C9: um ciclo de cada vez.
const chaveBDIndicadores = "indicadores"

// Publicador é o que o calculador precisa do produtor Kafka. O kafka.Produtor cumpre-o; os testes usam um falso.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// Calculador corre o cálculo dos indicadores a cada período, sobre uma cópia da janela, fora das goroutines
// que consomem os tópicos.
type Calculador struct {
	janela  *Janela
	bd      AcessoDados
	pub     Publicador
	rel     relogio.Relogio
	log     *slog.Logger
	periodo time.Duration
	duracao time.Duration // JANELA_INDICADORES

	// aoCalcular, se existir, recebe os indicadores de cada ciclo (as regras LIMIAR da T32). Uma falha fica no log.
	aoCalcular func(context.Context, []mensagens.Indicador) error

	ciclos       *metricas.Contador
	falhasGravar *metricas.Contador
	publicados   *metricas.Contador
	tempoDeCiclo *metricas.Latencia
}

// NovoCalculador liga o cálculo à janela, ao C9 e ao produtor.
func NovoCalculador(j *Janela, bd AcessoDados, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo,
	periodo, duracao time.Duration) *Calculador {
	return &Calculador{janela: j, bd: bd, pub: pub, rel: rel, log: log.With("parte", "indicadores"), periodo: periodo, duracao: duracao,
		ciclos: reg.Contador("indicadores_ciclos"), falhasGravar: reg.Contador("indicadores_falhas_gravar"),
		publicados: reg.Contador("indicadores_publicados"), tempoDeCiclo: reg.Latencia("indicadores_ciclo")}
}

// Executar faz um ciclo logo e depois um a cada período, até o contexto terminar. Um ciclo que falha fica no
// log; o seguinte tenta de novo.
func (c *Calculador) Executar(ctx context.Context) error {
	ticker := c.rel.NovoTicker(c.periodo)
	defer ticker.Parar()
	for {
		if err := c.Ciclo(ctx); err != nil && !errors.Is(err, context.Canceled) {
			c.log.Warn("ciclo de indicadores falhou", "erro", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
		}
	}
}

// Ciclo calcula os indicadores da janela que termina agora (arredondado ao período, para que uma repetição no
// mesmo período atualize as mesmas linhas), grava-os num lote e publica cada um. Uma falha a gravar fica no log
// e não impede a publicação: o painel e as regras de alerta (T32) usam o tópico.
func (c *Calculador) Ciclo(ctx context.Context) error {
	agora := c.rel.Agora()
	fim := agora.UTC().Truncate(c.periodo)
	c.janela.Descartar(fim.Add(-2 * c.duracao))
	inds := Calcular(c.janela.Copia(), fim, c.duracao, agora)
	if len(inds) == 0 {
		return nil
	}
	if err := c.bd.Executar(ctx, "indicadores.gravar_indicadores", chaveBDIndicadores,
		acessobd.GravarIndicadoresParams{Indicadores: inds}, nil); err != nil {
		c.falhasGravar.Inc()
		c.log.Warn("indicadores não gravados; publicam-se na mesma", "erro", err)
	}
	for _, ind := range inds {
		if _, err := c.pub.Publicar(ctx, mensagens.TopicoIndicadores, mensagens.ChaveIndicador(ind.Nome, ind.Ambito),
			mensagens.TipoIndicador, ind); err != nil {
			return fmt.Errorf("publicar %s|%s: %w", ind.Nome, ind.Ambito, err)
		}
		c.publicados.Inc()
	}
	if c.aoCalcular != nil {
		if err := c.aoCalcular(ctx, inds); err != nil {
			c.log.Warn("avaliação das regras de limiar falhou; repete no próximo ciclo", "erro", err)
		}
	}
	c.ciclos.Inc()
	c.tempoDeCiclo.Observar(c.rel.Agora().Sub(agora))
	c.log.Debug("indicadores publicados", "n", len(inds), "periodo_fim", fim)
	return nil
}
