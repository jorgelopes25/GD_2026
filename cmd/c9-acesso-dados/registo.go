package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Operacao é uma operação com nome que o C9 sabe executar. Cada uma corre numa transação MySQL.
// Nunca se constrói SQL a partir dos parâmetros: só há consultas fixas com ?.
type Operacao struct {
	Nome      string
	Esquemas  []string // para documentação e auditoria
	Executar  func(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error)
	SoLeitura bool // corre numa transação READ ONLY e não fica registada em controlo.pedido_processado
}

// operacoes é preenchido em init() pelos ficheiros operacoes_<dominio>.go.
var operacoes = map[string]Operacao{}

// registar acrescenta uma operação. Um nome repetido é erro de programação e para o arranque.
func registar(op Operacao) {
	if _, existe := operacoes[op.Nome]; existe {
		panic(fmt.Sprintf("operação %s registada duas vezes", op.Nome))
	}
	operacoes[op.Nome] = op
}
