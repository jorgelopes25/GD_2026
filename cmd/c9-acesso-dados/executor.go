package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Erros tipificados que as operações devolvem. O executor traduz cada um num código de resposta.
var (
	ErrNaoEncontrado = errors.New("não encontrado")
	ErrConflito      = errors.New("conflito")
	ErrDuplicado     = errors.New("duplicado")
	ErrValidacao     = errors.New("valor inválido")
)

// Códigos MySQL que interessam ao mapeamento.
const (
	erroChaveDuplicada = 1062
	erroCheck          = 3819
)

// janelaIdempotencia é quanto tempo se guardam as respostas para pedidos repetidos.
const janelaIdempotencia = 24 * time.Hour

// Executor corre os pedidos: valida, verifica a idempotência, executa numa transação e grava a resposta.
type Executor struct {
	db      *sql.DB
	timeout time.Duration
	log     *slog.Logger
	relogio relogio.Relogio
	// metricas: pedidos_<operacao>, erros_<codigo> e latencia_transacao. Nil nos testes (não regista nada).
	metricas *metricas.Registo
}

func novoExecutor(db *sql.DB, timeout time.Duration, log *slog.Logger, rel relogio.Relogio) *Executor {
	return &Executor{db: db, timeout: timeout, log: log, relogio: rel}
}

// comMetricas liga o executor ao registo de métricas do serviço.
func (e *Executor) comMetricas(reg *metricas.Registo) *Executor {
	e.metricas = reg
	return e
}

// Tratar é o Tratador do servidor de pedidos: recebe o envelope e devolve a RespostaBD. Nunca devolve erro:
// falhas viram respostas com sucesso=false.
func (e *Executor) Tratar(ctx context.Context, env mensagens.Envelope) any {
	operacao, r := e.tratar(ctx, env)
	if e.metricas != nil {
		if operacao == "" {
			operacao = "desconhecida"
		}
		e.metricas.Contador("pedidos_" + operacao).Inc()
		if !r.Sucesso {
			e.metricas.Contador("erros_" + string(r.Codigo)).Inc()
		}
	}
	return r
}

// tratar devolve o nome da operação, se for conhecida, e a resposta.
func (e *Executor) tratar(ctx context.Context, env mensagens.Envelope) (string, mensagens.RespostaBD) {
	var p mensagens.PedidoBD
	if err := mensagens.Desembrulhar(env, mensagens.TipoPedidoBD, &p); err != nil {
		return "", respostaErro("", mensagens.CodigoInvalido, err.Error())
	}
	if err := p.Validar(); err != nil {
		return "", respostaErro(p.PedidoID, mensagens.CodigoInvalido, err.Error())
	}
	op, ok := operacoes[p.Operacao]
	if !ok {
		return "", respostaErro(p.PedidoID, mensagens.CodigoInvalido, "operação desconhecida: "+p.Operacao)
	}
	if guardada, ok, err := e.consultarGuardada(ctx, p.PedidoID); err != nil {
		e.log.Error("consulta de idempotência falhou", "pedido_id", p.PedidoID, "erro", err)
		return op.Nome, respostaErro(p.PedidoID, mensagens.CodigoErroInterno, "erro interno")
	} else if ok {
		return op.Nome, guardada
	}
	return op.Nome, e.executar(ctx, op, env.Origem, p)
}

// executar corre a operação numa transação. Em caso de erro, faz ROLLBACK e devolve a resposta de erro.
func (e *Executor) executar(ctx context.Context, op Operacao, origem string, p mensagens.PedidoBD) mensagens.RespostaBD {
	ctx, cancelar := context.WithTimeout(ctx, e.timeout)
	defer cancelar()
	if e.metricas != nil {
		inicio := e.relogio.Agora()
		defer func() { e.metricas.Latencia("latencia_transacao").Observar(e.relogio.Agora().Sub(inicio)) }()
	}

	tx, err := e.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: op.SoLeitura})
	if err != nil {
		return e.traduzir(p.PedidoID, fmt.Errorf("abrir transação: %w", err))
	}
	dados, err := op.Executar(ctx, tx, p.Parametros)
	if err != nil {
		tx.Rollback()
		return e.traduzir(p.PedidoID, err)
	}
	dadosJSON, err := json.Marshal(dados)
	if err != nil {
		tx.Rollback()
		return e.traduzir(p.PedidoID, fmt.Errorf("serializar resposta: %w", err))
	}
	resposta := mensagens.RespostaBD{PedidoID: p.PedidoID, Sucesso: true, Codigo: mensagens.CodigoOK, Dados: dadosJSON}

	if !op.SoLeitura {
		// Gravar o registo na mesma transação: ou ficam ambos ou nenhum.
		guardada, err := json.Marshal(resposta)
		if err != nil {
			tx.Rollback()
			return e.traduzir(p.PedidoID, fmt.Errorf("serializar resposta guardada: %w", err))
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO controlo.pedido_processado (pedido_id, origem, operacao, resposta, processado_em) VALUES (?, ?, ?, ?, ?)`,
			p.PedidoID, origem, op.Nome, guardada, e.relogio.Agora().UTC())
		if err != nil {
			tx.Rollback()
			if ja, ok := e.respostaDeCorridaIdempotente(ctx, err, p.PedidoID); ok {
				return ja
			}
			return e.traduzir(p.PedidoID, fmt.Errorf("registar pedido: %w", err))
		}
	}
	if err := tx.Commit(); err != nil {
		return e.traduzir(p.PedidoID, fmt.Errorf("confirmar transação: %w", err))
	}
	return resposta
}

// respostaDeCorridaIdempotente: se dois pedidos iguais correram ao mesmo tempo e o segundo bateu na chave, devolve
// a resposta que o primeiro deixou gravada.
func (e *Executor) respostaDeCorridaIdempotente(ctx context.Context, err error, pedidoID string) (mensagens.RespostaBD, bool) {
	var my *mysql.MySQLError
	if !errors.As(err, &my) || my.Number != erroChaveDuplicada {
		return mensagens.RespostaBD{}, false
	}
	guardada, ok, errC := e.consultarGuardada(ctx, pedidoID)
	return guardada, ok && errC == nil
}

// consultarGuardada devolve a resposta de um pedido já processado, se existir.
func (e *Executor) consultarGuardada(ctx context.Context, pedidoID string) (mensagens.RespostaBD, bool, error) {
	var bruto []byte
	err := e.db.QueryRowContext(ctx, `SELECT resposta FROM controlo.pedido_processado WHERE pedido_id = ?`, pedidoID).Scan(&bruto)
	if errors.Is(err, sql.ErrNoRows) {
		return mensagens.RespostaBD{}, false, nil
	}
	if err != nil {
		return mensagens.RespostaBD{}, false, err
	}
	var r mensagens.RespostaBD
	if err := json.Unmarshal(bruto, &r); err != nil {
		return mensagens.RespostaBD{}, false, err
	}
	return r, true, nil
}

// traduzir transforma um erro numa resposta. O SQL e os detalhes internos ficam no log, não na resposta.
func (e *Executor) traduzir(pedidoID string, err error) mensagens.RespostaBD {
	var my *mysql.MySQLError
	switch {
	case errors.Is(err, ErrNaoEncontrado):
		return respostaErro(pedidoID, mensagens.CodigoNaoEncontrado, err.Error())
	case errors.Is(err, ErrConflito):
		return respostaErro(pedidoID, mensagens.CodigoConflito, err.Error())
	case errors.Is(err, ErrDuplicado):
		return respostaErro(pedidoID, mensagens.CodigoDuplicado, err.Error())
	case errors.Is(err, ErrValidacao):
		return respostaErro(pedidoID, mensagens.CodigoInvalido, err.Error())
	case errors.As(err, &my) && my.Number == erroChaveDuplicada:
		return respostaErro(pedidoID, mensagens.CodigoDuplicado, "chave duplicada")
	case errors.As(err, &my) && my.Number == erroCheck:
		return respostaErro(pedidoID, mensagens.CodigoConflito, "regra de integridade violada")
	}
	e.log.Error("erro interno ao executar pedido", "pedido_id", pedidoID, "erro", err)
	return respostaErro(pedidoID, mensagens.CodigoErroInterno, "erro interno")
}

func respostaErro(pedidoID string, codigo mensagens.CodigoResposta, detalhe string) mensagens.RespostaBD {
	return mensagens.RespostaBD{PedidoID: pedidoID, Sucesso: false, Codigo: codigo, Erro: detalhe}
}

// limparPedidos apaga os registos de idempotência com mais de 24 h. Corre pelo sistema.limpar_pedidos e de hora a hora.
func (e *Executor) limparPedidos(ctx context.Context) error {
	op, ok := operacoes["sistema.limpar_pedidos"]
	if !ok {
		return errors.New("operação sistema.limpar_pedidos não registada")
	}
	agora := e.relogio.Agora()
	params, err := json.Marshal(map[string]time.Time{"antes_de": agora.Add(-janelaIdempotencia).UTC()})
	if err != nil {
		return err
	}
	r := e.executar(ctx, op, "c9-acesso-dados", mensagens.PedidoBD{
		PedidoID: "limpeza-" + agora.Format("20060102T1504"), Operacao: op.Nome, Parametros: params})
	if !r.Sucesso {
		return fmt.Errorf("limpeza falhou: %s: %s", r.Codigo, r.Erro)
	}
	return nil
}
