package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func executorSemBd() *Executor {
	return novoExecutor(nil, 0, slog.New(slog.NewTextHandler(io.Discard, nil)), relogio.Real())
}

func TestRegistarDuplicadoParaOArranque(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registar um nome repetido devia entrar em pânico")
		}
	}()
	registar(Operacao{Nome: "sistema.ping"})
}

func TestTraduzirErrosParaCodigos(t *testing.T) {
	e := executorSemBd()
	casos := []struct {
		nome   string
		erro   error
		codigo mensagens.CodigoResposta
	}{
		{"não encontrado", ErrNaoEncontrado, mensagens.CodigoNaoEncontrado},
		{"conflito", ErrConflito, mensagens.CodigoConflito},
		{"duplicado", ErrDuplicado, mensagens.CodigoDuplicado},
		{"valor inválido", ErrValidacao, mensagens.CodigoInvalido},
		{"chave duplicada no MySQL", &mysql.MySQLError{Number: erroChaveDuplicada, Message: "Duplicate entry"}, mensagens.CodigoDuplicado},
		{"CHECK no MySQL", &mysql.MySQLError{Number: erroCheck, Message: "Check constraint"}, mensagens.CodigoConflito},
		{"erro desconhecido", errors.New("SELECT * FROM segredo"), mensagens.CodigoErroInterno},
	}
	for _, c := range casos {
		r := e.traduzir("P1", c.erro)
		if r.Sucesso || r.Codigo != c.codigo {
			t.Errorf("%s: código %s (sucesso %v); esperado %s", c.nome, r.Codigo, r.Sucesso, c.codigo)
		}
	}
	// O erro interno não expõe o SQL.
	if r := e.traduzir("P1", errors.New("SELECT * FROM segredo")); strings.Contains(r.Erro, "segredo") {
		t.Fatalf("a resposta expôs detalhes internos: %q", r.Erro)
	}
}

func envelopePedido(t *testing.T, tipo string, p mensagens.PedidoBD) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "c0-gateway", "c0-1", p, relogio.Real().Agora())
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestTratarRecusaTipoErradoEOperacaoDesconhecida(t *testing.T) {
	e := executorSemBd()
	ctx := context.Background()

	errado := envelopePedido(t, "outro_tipo", mensagens.PedidoBD{PedidoID: "P1", Operacao: "sistema.ping", Parametros: json.RawMessage(`{}`)})
	if r := e.Tratar(ctx, errado).(mensagens.RespostaBD); r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("tipo errado: %s", r.Codigo)
	}

	desconhecida := envelopePedido(t, mensagens.TipoPedidoBD, mensagens.PedidoBD{PedidoID: "P2", Operacao: "sql.livre", ChaveOrdenacao: "X", Parametros: json.RawMessage(`{}`)})
	r := e.Tratar(ctx, desconhecida).(mensagens.RespostaBD)
	if r.Codigo != mensagens.CodigoInvalido || !strings.Contains(r.Erro, "operação desconhecida") {
		t.Fatalf("operação desconhecida: %+v", r)
	}
	if r.PedidoID != "P2" {
		t.Fatalf("a resposta devia trazer o pedido_id: %q", r.PedidoID)
	}
}

// As recusas contam como pedidos (com a operação, ou "desconhecida") e como erros pelo código.
func TestTratarContaPedidosEErrosNasMetricas(t *testing.T) {
	reg := metricas.Novo()
	e := executorSemBd().comMetricas(reg)
	ctx := context.Background()
	e.Tratar(ctx, envelopePedido(t, mensagens.TipoPedidoBD, mensagens.PedidoBD{PedidoID: "P3", Operacao: "sql.livre",
		ChaveOrdenacao: "X", Parametros: json.RawMessage(`{}`)}))
	e.Tratar(ctx, envelopePedido(t, "outro_tipo", mensagens.PedidoBD{PedidoID: "P4", Operacao: "sistema.ping"}))
	m := reg.Instantaneo()
	if m["pedidos_desconhecida"] != int64(2) || m["erros_INVALIDO"] != int64(2) {
		t.Fatalf("métricas: %v", m)
	}
}

func TestNenhumaOperacaoAceitaSQLLivre(t *testing.T) {
	// Só operações com nome registadas. Nenhuma se chama "sql" ou "executar".
	for nome := range operacoes {
		if strings.Contains(nome, "sql") || strings.HasPrefix(nome, "executar") {
			t.Fatalf("operação %s parece SQL livre", nome)
		}
	}
}
