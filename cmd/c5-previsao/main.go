// c5-previsao prevê a ocupação dos cais a 15, 30 e 60 minutos a partir do estado atual e da escala horária,
// assinala o risco de saturação e publica em previsoes (modelo em docs/modelo_previsao.md).
//
// A memória vem de três tópicos, relidos desde o início no arranque e seguidos depois: configuracao (cais),
// estado (ocupação) e escalas (o último registo de cada serviço). Reler escalas no arranque substitui o
// alocacao.listar_escalas da especificação, que só existe quando o C4 gravar as escalas (T26).
//
//	PORTA_SAUDE=8005 go run ./cmd/c5-previsao
package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c5-previsao", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	periodo := config.Duracao("PERIODO_PREVISAO", 60*time.Second)
	horizontes, err := lerHorizontes(config.Texto("HORIZONTES", "15m,30m,60m"))
	if err != nil {
		return err
	}
	limiar := config.Real("LIMIAR_SATURACAO", 0.9)
	if limiar <= 0 || limiar > 1 {
		return fmt.Errorf("LIMIAR_SATURACAO tem de estar em ]0, 1]: %v", limiar)
	}

	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	ligacao, cancelar := context.WithTimeout(ctx, 10*time.Second)
	err = prod.Ligar(ligacao)
	cancelar()
	if err != nil {
		return err
	}
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	mem := NovaMemoria()
	fontes := []struct {
		topico  string
		aplicar func(mensagens.Envelope) error
	}{
		{mensagens.TopicoConfiguracao, mem.AplicarConfiguracao},
		{mensagens.TopicoEstado, mem.AplicarEstado},
		{mensagens.TopicoEscalas, mem.AplicarEscala},
	}
	partes := map[string]func(context.Context) error{}
	for _, f := range fontes {
		tratar := func(m kafka.Mensagem) {
			if err := f.aplicar(m.Envelope); err != nil {
				b.Log.Warn("mensagem ignorada", "topico", m.Topico, "posicao", m.Posicao, "erro", err)
			}
		}
		carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
		pos, err := kafka.CarregarAteAoFim(carga, kcfg, []string{f.topico}, func(m kafka.Mensagem) error { tratar(m); return nil })
		cancelarCarga()
		if err != nil {
			return fmt.Errorf("carregar %s: %w", f.topico, err)
		}
		cons, err := kafka.NovoConsumidor(kcfg, []string{f.topico}, kafka.ComPosicoes(pos))
		if err != nil {
			return err
		}
		defer cons.Fechar()
		partes[f.topico] = func(ctx context.Context) error {
			return cons.Executar(ctx, func(_ context.Context, m kafka.Mensagem) error { tratar(m); return nil })
		}
	}

	previsor := NovoPrevisor(mem, bd, prod, b.Relogio, b.Log, b.Metricas, horizontes, limiar)
	partes["previsao"] = func(ctx context.Context) error { return previsor.Executar(ctx, periodo) }

	e := mem.Entrada(b.Relogio.Agora())
	b.Log.Info("C5 pronto", "cais_ativos", e.Capacidade, "escalas_futuras", len(e.Escalas), "periodo", periodo.String(),
		"horizontes", config.Texto("HORIZONTES", "15m,30m,60m"), "limiar", limiar)
	b.MarcarPronto()
	return servico.CorrerPartes(ctx, partes)
}

// lerHorizontes lê HORIZONTES ("15m,30m,60m"). Cada horizonte tem de ser um número inteiro de minutos, positivo.
func lerHorizontes(texto string) ([]time.Duration, error) {
	var hs []time.Duration
	vistos := map[time.Duration]bool{}
	for _, parte := range strings.Split(texto, ",") {
		parte = strings.TrimSpace(parte)
		if parte == "" {
			continue
		}
		h, err := time.ParseDuration(parte)
		if err != nil || h <= 0 || h%time.Minute != 0 {
			return nil, fmt.Errorf("HORIZONTES: %q não é um número positivo de minutos (ex. 15m)", parte)
		}
		if vistos[h] {
			return nil, fmt.Errorf("HORIZONTES: %q repetido", parte)
		}
		vistos[h] = true
		hs = append(hs, h)
	}
	if len(hs) == 0 {
		return nil, fmt.Errorf("HORIZONTES vazio")
	}
	return hs, nil
}
