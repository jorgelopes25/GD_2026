package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
)

// Operações do C5 sobre o esquema previsao.
func init() {
	registar(Operacao{Nome: "previsao.gravar", Esquemas: []string{"previsao"}, Executar: gravarPrevisao})
}

// gravarPrevisao guarda uma previsão no registo (O1.3.d). O resultado é a mensagem publicada, em JSON.
func gravarPrevisao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.GravarPrevisaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	// O resultado tem de ser um objeto: um RawMessage vazio chega como null, que é JSON válido mas não serve.
	if p.CalculadaEm.IsZero() || p.HorizonteMin < 0 || !json.Valid(p.Resultado) || !strings.HasPrefix(strings.TrimSpace(string(p.Resultado)), "{") {
		return nil, ErrValidacao
	}
	r, err := tx.ExecContext(ctx,
		`INSERT INTO previsao.registo_previsao (calculada_em, horizonte_min, resultado) VALUES (?, ?, ?)`,
		p.CalculadaEm.UTC(), p.HorizonteMin, string(p.Resultado))
	if err != nil {
		return nil, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return nil, err
	}
	return acessobd.PrevisaoGravada{PrevisaoID: id}, nil
}
