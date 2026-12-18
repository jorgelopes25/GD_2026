package main

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/go-sql-driver/mysql"
)

// Números de erro MySQL que as operações tratam à parte.
const (
	mysqlChaveEstrangeira = 1452 // inserir ou atualizar com referência inexistente
	mysqlFilhosExistem    = 1451 // apagar algo que ainda tem filhos
)

// numeroMySQL devolve o número de erro MySQL, ou 0 se o erro não vier do MySQL.
func numeroMySQL(err error) uint16 {
	var my *mysql.MySQLError
	if errors.As(err, &my) {
		return my.Number
	}
	return 0
}

// lerParams descodifica os parâmetros de uma operação. Parâmetros mal formados são ErrValidacao.
func lerParams(params json.RawMessage, destino any) error {
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(params, destino); err != nil {
		return ErrValidacao
	}
	return nil
}

// semLinhas converte "nenhuma linha" em NAO_ENCONTRADO.
func semLinhas(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNaoEncontrado
	}
	return err
}
