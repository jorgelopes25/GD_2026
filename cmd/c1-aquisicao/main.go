// c1-aquisicao recebe eventos das fontes (HTTP e UDP), valida-os, deduplica-os, ordena-os e publica-os no Kafka.
// A cadeia é receber → validar → deduplicar → ordenar → publicar; nesta tarefa só o validador faz trabalho,
// e os outros filtros são passagens (T12 e T13 preenchem-nos).
//
//	PORTA_SAUDE=8001 go run ./cmd/c1-aquisicao
//	curl -si -X POST localhost:8081/eventos -d '{"evento_id":"EVT001",...}'
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c1-aquisicao", correr)
}

// correr liga a receção, a cadeia e o produtor, e espera pelo fim do contexto para parar por ordem.
func correr(ctx context.Context, b *servico.Base) error {
	portaHTTP := config.Inteiro("PORTA_HTTP", 8081)
	portaUDP := config.Inteiro("PORTA_UDP", 9000)
	tamanhoMax := config.Inteiro("TAMANHO_MAX_BYTES", 8192)
	capacidade := config.Inteiro("CAPACIDADE_CANAL", 10000)
	if tamanhoMax < 1 || capacidade < 1 {
		return fmt.Errorf("TAMANHO_MAX_BYTES e CAPACIDADE_CANAL têm de ser positivos")
	}

	prod, err := kafka.NovoProdutor(kafka.Config{
		Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio,
	})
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

	entrada := make(chan Item, capacidade)
	rececao := novaRececao(entrada, tamanhoMax, b.Relogio, b.Metricas, b.Log)
	publicador := novoPublicador(prod, b.Metricas, b.Log)
	cadeia := novaCadeia(entrada, capacidade, b.Log, publicador,
		&Validador{Rel: b.Relogio},
		&Passagem{NomeFiltro: "deduplicador"},
		&Passagem{NomeFiltro: "ordenador"},
	)
	// A cadeia não usa o contexto de paragem: esvazia-se sozinha. Só é cancelada se passar o prazo.
	ctxCadeia, cancelarCadeia := context.WithCancel(context.Background())
	defer cancelarCadeia()
	feita := cadeia.Executar(ctxCadeia)

	ouvinteHTTP, err := net.Listen("tcp", fmt.Sprintf(":%d", portaHTTP))
	if err != nil {
		return fmt.Errorf("escutar HTTP na porta %d: %w", portaHTTP, err)
	}
	servidor := &http.Server{Handler: rececao.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go servidor.Serve(ouvinteHTTP)

	conexaoUDP, err := net.ListenPacket("udp", fmt.Sprintf(":%d", portaUDP))
	if err != nil {
		servidor.Close()
		return fmt.Errorf("escutar UDP na porta %d: %w", portaUDP, err)
	}
	udpFechado := make(chan struct{})
	go func() {
		rececao.OuvirUDP(conexaoUDP)
		close(udpFechado)
	}()

	b.MarcarPronto()
	<-ctx.Done()

	// Paragem: primeiro deixa de entrar material, depois esvazia a cadeia.
	b.Log.Info("a parar a receção")
	fim, cancelarFim := context.WithTimeout(context.Background(), tempoDeParagem)
	servidor.Shutdown(fim)
	cancelarFim()
	conexaoUDP.Close()
	<-udpFechado
	rececao.Fechar()

	select {
	case <-feita:
	case <-time.After(tempoDeParagem):
		b.Log.Warn("canais não esvaziaram a tempo; a abortar a publicação em curso")
		cancelarCadeia()
		<-feita
	}
	return nil
}
