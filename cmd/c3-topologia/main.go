// c3-topologia é o dono da configuração física: carrega a topologia de referência na primeira execução, trata os
// comandos topologia.* do Gestor (validar, gravar pelo C9, publicar em configuracao) e publica a configuração.
//
//	PORTA_SAUDE=8000 go run ./cmd/c3-topologia
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// grupoC3 é o grupo de consumidores dos comandos topologia.*.
const grupoC3 = "c3-topologia"

// prefixoC3 é o prefixo dos comandos que o C3 trata.
const prefixoC3 = "topologia."

func main() {
	servico.Executar("c3-topologia", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	caminho := config.Texto("FICHEIRO_TOPOLOGIA", "dados/topologia_referencia.json")
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}

	cli, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer cli.Fechar()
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

	arm := &armazemC9{cli: cli}
	carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
	n, err := arrancar(carga, arm, prod, caminho, b.Log)
	cancelarCarga()
	if err != nil {
		return fmt.Errorf("carregar a topologia: %w", err)
	}
	b.Log.Info("configuração publicada", "elementos", n)

	c := &Comandos{arm: arm, pub: prod, log: b.Log}
	erros := make(chan error, 1)
	go func() {
		erros <- gestor.Servir(ctx, kcfg, grupoC3, prefixoC3, c.tratadores())
	}()
	b.MarcarPronto()

	select {
	case <-ctx.Done():
		return nil
	case err := <-erros:
		return err
	}
}
