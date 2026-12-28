// c6-gestao-indicadores regista as anomalias, calcula os indicadores, avalia as regras de alerta e trata as
// exportações. Cada parte corre na sua goroutine; as tarefas seguintes acrescentam as suas (T31 indicadores,
// T32 alertas, T34 exportação). Uma parte que falhe termina o serviço, e o Compose reinicia-o.
//
//	PORTA_SAUDE=8006 go run ./cmd/c6-gestao-indicadores
package main

import (
	"context"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c6-gestao-indicadores", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	registo := NovoRegistoAnomalias(bd, b.Log, b.Metricas)
	anomalias, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoAnomalias}, kafka.ComGrupo(grupoAnomalias))
	if err != nil {
		return err
	}
	defer anomalias.Fechar()
	comandos := &Comandos{bd: bd, log: b.Log}

	b.MarcarPronto()
	return servico.CorrerPartes(ctx, map[string]func(context.Context) error{
		"anomalias": func(ctx context.Context) error { return anomalias.Executar(ctx, registo.Tratar) },
		"comandos": func(ctx context.Context) error {
			return gestor.Servir(ctx, kcfg, grupoComandos, prefixoComandos, comandos.tratadores())
		},
	})
}
