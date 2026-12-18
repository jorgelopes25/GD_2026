package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Operações de sistema: ping (para medir a latência e verificar a ligação) e limpeza dos pedidos processados.
func init() {
	registar(Operacao{
		Nome:      "sistema.ping",
		Esquemas:  nil,
		SoLeitura: true,
		Executar: func(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
			var um int
			if err := tx.QueryRowContext(ctx, `SELECT 1`).Scan(&um); err != nil {
				return nil, err
			}
			return map[string]bool{"ok": um == 1}, nil
		},
	})
	registar(Operacao{
		Nome:     "sistema.limpar_pedidos",
		Esquemas: []string{"controlo"},
		Executar: func(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
			var p struct {
				AntesDe time.Time `json:"antes_de"` // instante de corte, calculado por quem chama (relógio injetado)
			}
			if err := json.Unmarshal(params, &p); err != nil || p.AntesDe.IsZero() {
				return nil, ErrValidacao
			}
			r, err := tx.ExecContext(ctx, `DELETE FROM controlo.pedido_processado WHERE processado_em < ?`, p.AntesDe.UTC())
			if err != nil {
				return nil, err
			}
			apagados, _ := r.RowsAffected()
			return map[string]int64{"apagados": apagados}, nil
		},
	})
}
