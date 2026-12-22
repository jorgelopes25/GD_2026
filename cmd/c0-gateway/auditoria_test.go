package main

import (
	"context"
	"log/slog"
	"testing"
)

func TestGestorAuditoria(t *testing.T) {
	log := slog.Default()
	comandos := &ComandosFalso{}
	ga := NovoGestorAuditoria(comandos, log)

	ctx := context.Background()
	correlacaoID := "corr-123"
	utilizador := "gestor"
	comando := "topologia.gravar"
	params := map[string]any{"tipo": "CAIS", "id": "CAIS01"}

	err := ga.RegistarComando(ctx, correlacaoID, utilizador, comando, params)
	if err != nil {
		t.Fatalf("RegistarComando: %v", err)
	}

	err = ga.ConcluirComando(ctx, correlacaoID, true, map[string]any{"sucesso": true})
	if err != nil {
		t.Fatalf("ConcluirComando: %v", err)
	}
}

func TestRemoverSenhas(t *testing.T) {
	params := map[string]any{
		"utilizador":    "gestor",
		"palavra_passe": "secreto",
		"outros":        "dados",
	}

	resultado := RemoverSenhas(params).(map[string]any)

	if resultado["palavra_passe"] != "***" {
		t.Errorf("RemoverSenhas: esperado '***', obtive '%v'", resultado["palavra_passe"])
	}

	if resultado["utilizador"] != "gestor" {
		t.Errorf("RemoverSenhas: esperado 'gestor', obtive '%v'", resultado["utilizador"])
	}
}

func TestRemoverSenhasComOutrosNomes(t *testing.T) {
	params := map[string]any{
		"utilizador": "gestor",
		"senha":      "secreto1",
		"senha_hash": "secreto2",
	}

	resultado := RemoverSenhas(params).(map[string]any)

	if resultado["senha"] != "***" {
		t.Error("RemoverSenhas: não removeu 'senha'")
	}

	if resultado["senha_hash"] != "***" {
		t.Error("RemoverSenhas: não removeu 'senha_hash'")
	}
}
