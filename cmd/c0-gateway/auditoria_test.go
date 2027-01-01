package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestAuditoriaRegistaUtilizadorEConclui(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	if w := a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01"}`, c, true); w.Code != http.StatusCreated {
		t.Fatalf("escrita = %d %s", w.Code, w.Body.String())
	}
	if len(a.bd.auditoria) != 1 || len(a.bd.concluidas) != 1 {
		t.Fatalf("auditoria: %d registos, %d concluídos; esperado 1 e 1", len(a.bd.auditoria), len(a.bd.concluidas))
	}
	reg, fim := a.bd.auditoria[0], a.bd.concluidas[0]
	if reg.Utilizador != "gestor" || reg.Comando != a.cmds.ultima(t).comando || reg.CorrelacaoID == "" {
		t.Errorf("registo inesperado: %+v", reg)
	}
	if fim.CorrelacaoID != reg.CorrelacaoID || !fim.Sucesso {
		t.Errorf("conclusão inesperada: %+v", fim)
	}
}

func TestAuditoriaRegistaFalhaDoServico(t *testing.T) {
	a := novoAmbiente(t)
	a.cmds.resposta = mensagens.RespostaGestor{Sucesso: false, Codigo: mensagens.CodigoConflito, Erro: "versão antiga"}
	c := a.sessao(t, "gestor")
	a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01"}`, c, true)
	if len(a.bd.concluidas) != 1 || a.bd.concluidas[0].Sucesso || a.bd.concluidas[0].Erro != "versão antiga" {
		t.Fatalf("conclusão inesperada: %+v", a.bd.concluidas)
	}
}

func TestAuditoriaTapaSegredos(t *testing.T) {
	bruto := string(semSegredos(map[string]any{
		"utilizador":    "gestor",
		"palavra_passe": "segredo-1",
		"dentro":        []any{map[string]any{"token": "segredo-2", "nome": "CAIS01"}},
	}))
	if strings.Contains(bruto, "segredo-1") || strings.Contains(bruto, "segredo-2") {
		t.Fatalf("segredos na auditoria: %s", bruto)
	}
	if !strings.Contains(bruto, "CAIS01") || !strings.Contains(bruto, "gestor") {
		t.Fatalf("dados normais perdidos: %s", bruto)
	}
	if string(semSegredos(nil)) != "{}" {
		t.Fatal("parâmetros nulos devem dar {}")
	}
}
