// c6-gestao-indicadores regista as anomalias, calcula os indicadores, avalia as regras de alerta e trata as
// exportações. Cada parte corre na sua goroutine; as tarefas seguintes acrescentam as suas (T31 indicadores,
// T32 alertas, T34 exportação). Uma parte que falhe termina o serviço, e o Compose reinicia-o.
//
//	PORTA_SAUDE=8006 go run ./cmd/c6-gestao-indicadores
package main

import (
	"context"
	"errors"
	"fmt"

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
	return correrPartes(ctx, map[string]func(context.Context) error{
		"anomalias": func(ctx context.Context) error { return anomalias.Executar(ctx, registo.Tratar) },
		"comandos": func(ctx context.Context) error {
			return gestor.Servir(ctx, kcfg, grupoComandos, prefixoComandos, comandos.tratadores())
		},
	})
}

// correrPartes corre cada parte na sua goroutine. Quando uma termina com erro, cancela as outras, espera por
// elas e devolve esse erro; quando o contexto termina, devolve nil.
func correrPartes(ctx context.Context, partes map[string]func(context.Context) error) error {
	ctx, cancelar := context.WithCancel(ctx)
	defer cancelar()
	type fim struct {
		nome string
		err  error
	}
	fins := make(chan fim, len(partes))
	for nome, parte := range partes {
		go func() { fins <- fim{nome, parte(ctx)} }()
	}
	var primeiro error
	for range partes {
		f := <-fins
		if primeiro == nil && f.err != nil && !errors.Is(f.err, context.Canceled) {
			primeiro = fmt.Errorf("a parte %s parou: %w", f.nome, f.err)
		}
		if primeiro == nil && f.err == nil && ctx.Err() == nil {
			primeiro = fmt.Errorf("a parte %s terminou sem erro antes do fim do serviço", f.nome)
		}
		cancelar()
	}
	return primeiro
}
