// c0-gateway é a porta de entrada do Gestor: serve a aplicação web, a API REST e o stream SSE, e leva os comandos
// aos serviços pelo Kafka (internal/gestor). Não fala com a base de dados nem com os sensores.
//
//	PORTA_SAUDE=8000 PORTA_HTTP=8080 go run ./cmd/c0-gateway
//	curl -si localhost:8080/ | head -1
//
// Até à T23, as rotas que exigem sessão respondem 503. Em desenvolvimento, SEM_AUTENTICACAO=1 deixa passar.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c0-gateway", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	portaHTTP := config.Inteiro("PORTA_HTTP", 8080)
	timeout := config.Duracao("TIMEOUT_COMANDO", 5*time.Second)
	semAutenticacao := config.Booleano("SEM_AUTENTICACAO", false)

	cliente, err := gestor.NovoCliente(kafka.Config{
		Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio,
	})
	if err != nil {
		return err
	}
	defer cliente.Fechar()

	deps := &Dependencias{
		Comandos:          cliente,
		Projecoes:         projecoesVazias{},
		Difusor:           NovoDifusor(),
		Relogio:           b.Relogio,
		Log:               b.Log,
		TimeoutComando:    timeout,
		AutenticacaoAtiva: semAutenticacao,
	}
	if semAutenticacao {
		b.Log.Warn("autenticação desligada (SEM_AUTENTICACAO): só para desenvolvimento, até à T23")
	}

	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", portaHTTP))
	if err != nil {
		return fmt.Errorf("escutar HTTP na porta %d: %w", portaHTTP, err)
	}
	servidor := &http.Server{Handler: novoRouter(deps), ReadHeaderTimeout: 5 * time.Second}
	go servidor.Serve(ouvinte)

	b.MarcarPronto()
	<-ctx.Done()

	fim, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	return servidor.Shutdown(fim)
}
