//go:build integracao

package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// As previsões de teste têm calculada_em em 2001, para se poderem apagar sem tocar nas reais.
var instanteT30 = time.Date(2001, 1, 1, 10, 0, 0, 0, time.UTC)

func TestGravarPrevisao(t *testing.T) {
	e, db := prepararT33(t)
	limpar := func() { db.Exec(`DELETE FROM previsao.registo_previsao WHERE calculada_em < '2002-01-01'`) }
	limpar()
	t.Cleanup(limpar)

	resultado := json.RawMessage(`{"previsao_id":"P1","tipo_espaco":"CAIS","pontos":[{"horizonte_min":60}]}`)
	r := esperarSucesso(t, chamar(t, e, "previsao.gravar", acessobd.GravarPrevisaoParams{
		CalculadaEm: instanteT30, HorizonteMin: 60, Resultado: resultado}))
	var g acessobd.PrevisaoGravada
	if err := json.Unmarshal(r.Dados, &g); err != nil || g.PrevisaoID <= 0 {
		t.Fatalf("resposta: %s (%v)", r.Dados, err)
	}
	var horizonte int
	var tipo string
	if err := db.QueryRow(`SELECT horizonte_min, resultado->>'$.tipo_espaco' FROM previsao.registo_previsao WHERE previsao_id = ?`,
		g.PrevisaoID).Scan(&horizonte, &tipo); err != nil || horizonte != 60 || tipo != "CAIS" {
		t.Fatalf("linha gravada: %d %q (%v)", horizonte, tipo, err)
	}
	esperarCodigo(t, chamar(t, e, "previsao.gravar", acessobd.GravarPrevisaoParams{HorizonteMin: 60, Resultado: resultado}), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "previsao.gravar", acessobd.GravarPrevisaoParams{CalculadaEm: instanteT30, HorizonteMin: 60}), mensagens.CodigoInvalido)
}
