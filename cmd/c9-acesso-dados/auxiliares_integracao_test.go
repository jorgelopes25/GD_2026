//go:build integracao

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Prefixo dos dados de teste: tudo o que começa por T17- é apagado antes e depois de cada teste.
const prefixoT17 = "T17-"

var contadorPedidos atomic.Int64

// limparT17 apaga os dados de teste da T17 em todos os esquemas que as operações tocam.
func limparT17(t *testing.T, db *sql.DB) {
	t.Helper()
	comandos := []string{
		`DELETE FROM leitura.sessao WHERE utilizador LIKE 'T17-%'`,
		`DELETE FROM leitura.utilizador WHERE utilizador LIKE 'T17-%'`,
		`DELETE FROM leitura.projecao WHERE chave LIKE 'T17-%'`,
		`DELETE FROM leitura.posicao_topico WHERE topico LIKE 'T17-%'`,
		`DELETE FROM leitura.auditoria_comando WHERE correlacao_id LIKE 'T17-%'`,
		`DELETE FROM estado_virtual.evento_processado WHERE evento_id LIKE 'T17-%'`,
		`DELETE FROM estado_virtual.estado_espaco WHERE espaco_id LIKE 'T17-%'`,
		`DELETE FROM estado_virtual.sincronizacao_fonte WHERE fonte_id LIKE 'T17-%'`,
		`DELETE FROM estado_virtual.ocupacao_parque WHERE parque_id LIKE 'T17-%'`,
		`DELETE FROM alocacao.atribuicao WHERE atribuicao_id LIKE 'T17-%'`,
		`DELETE FROM alocacao.escala WHERE servico_id LIKE 'T17-%'`,
		`DELETE FROM topologia.fonte WHERE fonte_id LIKE 'T17-%'`,
		`DELETE FROM topologia.atuador WHERE atuador_id LIKE 'T17-%'`,
		`DELETE FROM topologia.espaco WHERE espaco_id LIKE 'T17-%'`,
		`DELETE FROM topologia.parque WHERE parque_id LIKE 'T17-%'`,
		`DELETE FROM controlo.pedido_processado WHERE pedido_id LIKE 'T-17-%'`,
	}
	for _, c := range comandos {
		if _, err := db.Exec(c); err != nil {
			t.Fatalf("limpar %s: %v", c, err)
		}
	}
}

// prepararT17 liga à base de dados, limpa os dados de teste e agenda nova limpeza no fim.
func prepararT17(t *testing.T) (*Executor, *sql.DB) {
	t.Helper()
	db := bdDeTeste(t)
	limparT17(t, db)
	t.Cleanup(func() { limparT17(t, db) })
	return executorReal(t, db), db
}

// chamar executa uma operação pelo caminho real do executor (transação, idempotência, tradução de erros).
func chamar(t *testing.T, e *Executor, operacao string, params any) mensagens.RespostaBD {
	t.Helper()
	op, ok := operacoes[operacao]
	if !ok {
		t.Fatalf("operação %s não registada", operacao)
	}
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("T-17-%s-%d", operacao, contadorPedidos.Add(1))
	return e.executar(context.Background(), op, "teste-t17", mensagens.PedidoBD{
		PedidoID: id, Operacao: operacao, ChaveOrdenacao: "T17", Parametros: b})
}

// esperarSucesso falha o teste se a resposta não for OK.
func esperarSucesso(t *testing.T, r mensagens.RespostaBD) mensagens.RespostaBD {
	t.Helper()
	if !r.Sucesso {
		t.Fatalf("esperado sucesso; resposta = %s: %s", r.Codigo, r.Erro)
	}
	return r
}

// esperarCodigo falha se a resposta não tiver o código dado.
func esperarCodigo(t *testing.T, r mensagens.RespostaBD, codigo mensagens.CodigoResposta) {
	t.Helper()
	if r.Sucesso || r.Codigo != codigo {
		t.Fatalf("código = %s (sucesso %v, %s); esperado %s", r.Codigo, r.Sucesso, r.Erro, codigo)
	}
}

// contarLinhas devolve quantas linhas satisfazem a consulta (com parâmetros).
func contarLinhas(t *testing.T, db *sql.DB, consulta string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(consulta, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// instante é um momento fixo para os testes temporais.
var instante = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

// timeMinuto converte minutos em duração (para os instantes dos eventos de teste).
func timeMinuto(m int) time.Duration { return time.Duration(m) * time.Minute }
