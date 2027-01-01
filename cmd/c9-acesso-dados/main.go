// c9-acesso-dados é o único serviço com credenciais da instância MySQL operacional. Recebe pedidos pelo Kafka
// (pedidos-bd), executa operações com nome numa transação e responde (respostas-bd).
//
//	PORTA_SAUDE=8001 go run ./cmd/c9-acesso-dados
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/pedidoresposta"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// grupoC9 é o grupo de consumidores dos pedidos. Só uma réplica o recebe de cada vez, por partição.
const grupoC9 = "c9-acesso-dados"

// intervaloLimpeza é o intervalo da limpeza dos registos de idempotência.
const intervaloLimpeza = time.Hour

func main() {
	servico.Executar("c9-acesso-dados", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	dsn := config.Texto("MYSQL_DSN", "c9:"+config.Texto("C9_DB_PASSWORD", "")+"@tcp(localhost:3306)/?parseTime=true&loc=UTC")
	timeout := config.Duracao("TIMEOUT_TRANSACAO", 5*time.Second)
	ligacoes := config.Inteiro("MAX_LIGACOES", 10)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("abrir MySQL: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(ligacoes)

	ping, cancelar := context.WithTimeout(ctx, 10*time.Second)
	err = db.PingContext(ping)
	cancelar()
	if err != nil {
		return fmt.Errorf("MySQL não responde ao PING: %w", err)
	}

	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	exec := novoExecutor(db, timeout, b.Log, b.Relogio).comMetricas(b.Metricas)

	erros := make(chan error, 2)
	go func() {
		erros <- pedidoresposta.Servir(ctx, kcfg, grupoC9, mensagens.TopicoPedidosBD, mensagens.TopicoRespostasBD,
			mensagens.TipoRespostaBD, exec.Tratar)
	}()
	go func() {
		t := b.Relogio.NovoTicker(intervaloLimpeza)
		defer t.Parar()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C():
				if err := exec.limparPedidos(ctx); err != nil && ctx.Err() == nil {
					b.Log.Error("limpeza dos pedidos processados falhou", "erro", err)
				}
			}
		}
	}()

	b.MarcarPronto()
	select {
	case <-ctx.Done():
		return nil
	case err := <-erros:
		if err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("servidor de pedidos parou: %w", err)
		}
		return err
	}
}
