// c2-estado-virtual aplica os eventos validados ao estado de cada espaço e do parque, grava-o no C9 e publica-o em
// estado. É o único escritor do estado (CQRS); a posição em eventos-validados fica no C9, na mesma transação.
//
//	go run ./cmd/c2-estado-virtual
//	RECONSTRUIR=true CONFIRMAR_RECONSTRUCAO=sim go run ./cmd/c2-estado-virtual   # apaga e reconstrói a projeção
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c2-estado-virtual", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	reconstruir := config.Booleano("RECONSTRUIR", false)
	if err := confirmarReconstrucao(reconstruir, config.Texto("CONFIRMAR_RECONSTRUCAO", "")); err != nil {
		return err
	}
	limiares, err := LerLimiares(config.Texto("LIMIARES_SYNC", "SENSOR_VAGA=90s/300s"))
	if err != nil {
		return err
	}
	periodoVigilancia := config.Duracao("PERIODO_VIGILANCIA", 10*time.Second)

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

	// Topologia: carrega o tópico configuracao até ao fim, depois continua a seguir as alterações.
	top := NovaTopologia()
	carga, cancelarCarga := context.WithTimeout(ctx, 60*time.Second)
	posConfig, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao}, func(m kafka.Mensagem) error {
		if _, err := top.AplicarEnvelope(m.Envelope); err != nil {
			b.Log.Warn("elemento de configuração ignorado", "posicao", m.Posicao, "erro", err)
		}
		return nil
	})
	cancelarCarga()
	if err != nil {
		return fmt.Errorf("carregar a topologia: %w", err)
	}

	aplicador := NovoAplicador(bd, prod, top, b.Relogio, b.Log, b.Metricas)
	vigilante := NovoVigilante(aplicador, limiares, periodoVigilancia, b.Metricas)

	var posEventos map[string]map[int32]int64
	if reconstruir {
		b.Log.Warn("RECONSTRUIR=true: a projeção do estado vai ser apagada e reconstruída")
		if posEventos, _, err = Reconstruir(ctx, aplicador, carregadorKafka(kcfg), b.Log); err != nil {
			return err
		}
	} else {
		if err := aplicador.Arrancar(ctx); err != nil {
			return err
		}
		if posEventos, err = aplicador.Posicoes(ctx); err != nil {
			return err
		}
	}

	seguidor, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(posConfig))
	if err != nil {
		return err
	}
	defer seguidor.Fechar()
	go func() {
		err := seguidor.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
			mudouParque, err := top.AplicarEnvelope(m.Envelope)
			if err != nil {
				b.Log.Warn("alteração de configuração ignorada", "posicao", m.Posicao, "erro", err)
				return nil
			}
			if mudouParque {
				return aplicador.MudouParque(ctx)
			}
			return nil
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			b.Log.Error("seguimento da topologia parou", "erro", err)
		}
	}()

	eventos, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoEventosValidados}, kafka.ComPosicoes(posEventos))
	if err != nil {
		return err
	}
	defer eventos.Fechar()

	go func() {
		if err := vigilante.Executar(ctx); err != nil && !errors.Is(err, context.Canceled) {
			b.Log.Error("vigilante de sincronização parou", "erro", err)
		}
	}()

	b.MarcarPronto()
	b.Log.Info("C2 pronto: a aplicar eventos-validados", "espacos", len(top.Espacos()))
	if err := eventos.Executar(ctx, aplicador.Tratar); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("consumo de eventos-validados parou: %w", err)
	}
	return nil
}
