//go:build integracao

package main

// Testes contra o MySQL operacional do Compose. Correm com: go test -tags=integracao ./cmd/c9-acesso-dados/...
// Variáveis: MYSQL_DSN (ou C9_DB_PASSWORD, com o DSN por omissão). A tabela controlo.pedido_processado é limpa
// para os pedidos T-*.

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var execucoesContar atomic.Int64

// Operações de teste: uma que escreve e depois falha, e outra que conta as execuções.
func init() {
	registar(Operacao{
		Nome: "teste.escrever_e_falhar",
		Executar: func(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
			if _, err := tx.ExecContext(ctx, `INSERT INTO controlo.pedido_processado (pedido_id, origem, operacao, resposta, processado_em) VALUES ('T-FALHA', 'teste', 'x', '{}', UTC_TIMESTAMP(3))`); err != nil {
				return nil, err
			}
			return nil, ErrValidacao // depois de escrever: tem de fazer ROLLBACK
		},
	})
	registar(Operacao{
		Nome: "teste.contar",
		Executar: func(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
			return map[string]int64{"n": execucoesContar.Add(1)}, nil
		},
	})
}

func bdDeTeste(t *testing.T) *sql.DB {
	t.Helper()
	dsn := config.Texto("MYSQL_DSN", "c9:"+config.Texto("C9_DB_PASSWORD", "")+"@tcp(localhost:3306)/?parseTime=true&loc=UTC")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("MySQL indisponível: %v", err)
	}
	t.Cleanup(func() {
		db.Exec(`DELETE FROM controlo.pedido_processado WHERE pedido_id LIKE 'T-%'`)
		db.Close()
	})
	db.Exec(`DELETE FROM controlo.pedido_processado WHERE pedido_id LIKE 'T-%'`)
	return db
}

func executorReal(t *testing.T, db *sql.DB) *Executor {
	return novoExecutor(db, 5*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)), relogio.Real())
}

func pedidoEnv(t *testing.T, id, operacao string) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(mensagens.TipoPedidoBD, "teste", "t-1", mensagens.PedidoBD{
		PedidoID: id, Operacao: operacao, ChaveOrdenacao: "X", Parametros: json.RawMessage(`{}`)}, relogio.Real().Agora())
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestOperacaoQueFalhaNaoDeixaNada(t *testing.T) {
	db := bdDeTeste(t)
	e := executorReal(t, db)
	r := e.Tratar(context.Background(), pedidoEnv(t, "T-A", "teste.escrever_e_falhar")).(mensagens.RespostaBD)
	if r.Sucesso || r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("resposta = %+v; esperado INVALIDO", r)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM controlo.pedido_processado WHERE pedido_id = 'T-FALHA'`).Scan(&n)
	if n != 0 {
		t.Fatalf("a escrita da operação que falhou ficou gravada (%d linhas): ROLLBACK não aconteceu", n)
	}
}

func TestPedidoRepetidoDevolveAResposta(t *testing.T) {
	db := bdDeTeste(t)
	e := executorReal(t, db)
	execucoesContar.Store(0)
	ctx := context.Background()
	env := pedidoEnv(t, "T-B", "teste.contar")

	primeira := e.Tratar(ctx, env).(mensagens.RespostaBD)
	segunda := e.Tratar(ctx, env).(mensagens.RespostaBD)
	// O MySQL normaliza o JSON guardado (espaços), por isso compara-se o conteúdo, não os bytes.
	var a, b map[string]int64
	json.Unmarshal(primeira.Dados, &a)
	json.Unmarshal(segunda.Dados, &b)
	if !primeira.Sucesso || a["n"] != b["n"] || a["n"] != 1 {
		t.Fatalf("primeira %s e segunda %s devem ser iguais", primeira.Dados, segunda.Dados)
	}
	if n := execucoesContar.Load(); n != 1 {
		t.Fatalf("a operação correu %d vezes; esperado 1 (o reenvio não reexecuta)", n)
	}
}

func TestSistemaPingNaoGuardaRegisto(t *testing.T) {
	db := bdDeTeste(t)
	e := executorReal(t, db)
	env := pedidoEnv(t, "T-PING", "sistema.ping")
	if r := e.Tratar(context.Background(), env).(mensagens.RespostaBD); !r.Sucesso {
		t.Fatalf("ping falhou: %+v", r)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM controlo.pedido_processado WHERE pedido_id = 'T-PING'`).Scan(&n)
	if n != 0 {
		t.Fatal("uma operação só de leitura não deve ficar registada")
	}
}
