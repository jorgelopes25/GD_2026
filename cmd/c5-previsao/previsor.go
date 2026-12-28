package main

import (
	"context"
	"encoding/json"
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

// chavePrevisaoCais é a chave da previsão dos cais no tópico previsoes (TIPO:<tipo_espaco>).
const chavePrevisaoCais = "TIPO:" + string(mensagens.EspacoCais)

// AcessoDados é o que o C5 precisa do C9. O acessobd.Cliente cumpre-o; os testes usam um falso.
type AcessoDados interface {
	Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
}

// Publicador publica mensagens no Kafka. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// Previsor corre o modelo a cada período sobre uma cópia da memória, grava a previsão no C9 e publica-a.
type Previsor struct {
	mem        *Memoria
	bd         AcessoDados
	pub        Publicador
	rel        relogio.Relogio
	log        *slog.Logger
	horizontes []time.Duration
	limiar     float64

	ciclos         *metricas.Contador
	falhasGravacao *metricas.Contador
	duracao        *metricas.Latencia
}

// NovoPrevisor liga as peças.
func NovoPrevisor(mem *Memoria, bd AcessoDados, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo,
	horizontes []time.Duration, limiar float64) *Previsor {
	return &Previsor{mem: mem, bd: bd, pub: pub, rel: rel, log: log.With("parte", "previsao"),
		horizontes: horizontes, limiar: limiar,
		ciclos: reg.Contador("ciclos_previsao"), falhasGravacao: reg.Contador("falhas_gravacao_previsao"),
		duracao: reg.Latencia("duracao_ciclo_previsao")}
}

// Executar faz um ciclo logo e depois um a cada período, até o contexto terminar. Um ciclo que falha fica no log;
// o seguinte tenta de novo.
func (p *Previsor) Executar(ctx context.Context, periodo time.Duration) error {
	ticker := p.rel.NovoTicker(periodo)
	defer ticker.Parar()
	for {
		if err := p.Ciclo(ctx); err != nil && !errors.Is(err, context.Canceled) {
			p.log.Warn("ciclo de previsão falhou", "erro", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
		}
	}
}

// Ciclo calcula, grava e publica uma previsão. A publicação é o que o painel e o C6 usam; por isso uma falha a
// gravar no registo histórico fica no log e não impede a publicação.
func (p *Previsor) Ciclo(ctx context.Context) error {
	inicio := p.rel.Agora()
	entrada := p.mem.Entrada(inicio)
	pontos := Prever(entrada, p.horizontes, p.limiar)
	if pontos == nil {
		p.log.Warn("sem cais ativos na topologia; nada a prever")
		return nil
	}
	prev := mensagens.Previsao{PrevisaoID: mensagens.NovoID(inicio), TipoEspaco: mensagens.EspacoCais, CalculadaEm: inicio, Pontos: pontos}
	if err := prev.Validar(); err != nil {
		return fmt.Errorf("previsão inválida: %w", err)
	}
	resultado, err := json.Marshal(prev)
	if err != nil {
		return err
	}
	maior := pontos[len(pontos)-1].HorizonteMin
	if err := p.bd.Executar(ctx, "previsao.gravar", chavePrevisaoCais,
		acessobd.GravarPrevisaoParams{CalculadaEm: inicio, HorizonteMin: maior, Resultado: resultado}, nil); err != nil {
		p.falhasGravacao.Inc()
		p.log.Warn("previsão não gravada no registo; publica-se na mesma", "erro", err)
	}
	if _, err := p.pub.Publicar(ctx, mensagens.TopicoPrevisoes, chavePrevisaoCais, mensagens.TipoPrevisao, prev); err != nil {
		return fmt.Errorf("publicar previsão: %w", err)
	}
	p.ciclos.Inc()
	p.duracao.Observar(p.rel.Agora().Sub(inicio))
	p.log.Debug("previsão publicada", "capacidade", entrada.Capacidade, "escalas", len(entrada.Escalas), "pontos", pontos)
	return nil
}
