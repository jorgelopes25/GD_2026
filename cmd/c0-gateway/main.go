// c0-gateway é a porta de entrada do Gestor: serve a aplicação web, a API REST e o stream SSE, e leva os comandos
// aos serviços pelo Kafka (internal/gestor). Sessões, utilizadores e auditoria ficam no C9 (internal/acessobd).
//
//	GESTOR_PALAVRA_PASSE=... PORTA_SAUDE=8000 PORTA_HTTP=8080 go run ./cmd/c0-gateway
//	curl -si localhost:8080/api/estado | head -1     # 401
//
// SEM_AUTENTICACAO=1 (só desenvolvimento) deixa tudo passar como GESTOR, sem precisar do C9.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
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
	inatividade := config.Duracao("SESSAO_INATIVIDADE", 15*time.Minute)
	usarTLS := config.Booleano("TLS", false)

	kcfg := kafka.Config{
		Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio,
	}
	cliente, err := gestor.NovoCliente(kcfg)
	if err != nil {
		return err
	}
	defer cliente.Fechar()

	deps := &Dependencias{
		Comandos:       cliente,
		Projecoes:      projecoesVazias{},
		Difusor:        NovoDifusor(),
		Relogio:        b.Relogio,
		Log:            b.Log,
		TimeoutComando: timeout,
		TLS:            usarTLS,
	}

	if semAutenticacao {
		b.Log.Warn("autenticação desligada (SEM_AUTENTICACAO): só para desenvolvimento")
	} else {
		bd, err := acessobd.Novo(kcfg)
		if err != nil {
			return err
		}
		defer bd.Fechar()

		utilizador := config.Texto("GESTOR_UTILIZADOR", "gestor")
		arranque, cancelar := context.WithTimeout(ctx, 15*time.Second)
		criado, err := CriarUtilizadorInicial(arranque, bd, utilizador, config.Texto("GESTOR_PALAVRA_PASSE", ""), custoBcrypt)
		cancelar()
		if err != nil {
			return err
		}
		if criado {
			b.Log.Info("utilizador inicial criado", "utilizador", utilizador, "papel", papelGestor)
		}

		deps.Sessoes = NovasSessoes(bd, b.Relogio, inatividade)
		deps.Autenticador, err = NovoAutenticador(bd, deps.Sessoes, b.Relogio, custoBcrypt)
		if err != nil {
			return err
		}
		deps.Comandos = &comandosAuditados{proximo: cliente, bd: bd, rel: b.Relogio, log: b.Log}
	}

	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", portaHTTP))
	if err != nil {
		return fmt.Errorf("escutar HTTP na porta %d: %w", portaHTTP, err)
	}
	servidor := &http.Server{Handler: novoRouter(deps), ReadHeaderTimeout: 5 * time.Second}
	if usarTLS {
		servidor.TLSConfig, err = configTLS(config.Texto("TLS_CERT", ""), config.Texto("TLS_CHAVE", ""), b.Relogio.Agora())
		if err != nil {
			ouvinte.Close()
			return err
		}
		go servidor.ServeTLS(ouvinte, "", "")
		b.Log.Info("HTTPS ligado", "porta", portaHTTP)
	} else {
		go servidor.Serve(ouvinte)
	}

	b.MarcarPronto()
	<-ctx.Done()

	fim, cancelarFim := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelarFim()
	return servidor.Shutdown(fim)
}
