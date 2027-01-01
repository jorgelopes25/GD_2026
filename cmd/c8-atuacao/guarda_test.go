package main

import (
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestGuardaRNF12(t *testing.T) {
	atuadores := map[string]mensagens.Atuador{
		"SINAL-CAIS03": {AtuadorID: "SINAL-CAIS03", Tipo: mensagens.AtuadorSinalizacao, EspacoID: "CAIS03", Ativo: true},
		"SINAL-CAIS04": {AtuadorID: "SINAL-CAIS04", Tipo: mensagens.AtuadorSinalizacao, EspacoID: "CAIS04", Ativo: false},
		"BARREIRA-1":   {AtuadorID: "BARREIRA-1", Tipo: "BARREIRA", EspacoID: "ACESSO-N", Ativo: true},
	}
	casos := []struct {
		atuador string
		estado  mensagens.EstadoSinalizacao
		ok      bool
	}{
		{"SINAL-CAIS03", mensagens.SinalAlerta, true},
		{"CANCELA-N", mensagens.SinalLivre, false},
		{"SINAL-CAIS04", mensagens.SinalLivre, false},
		{"BARREIRA-1", mensagens.SinalLivre, false},
		{"SINAL-CAIS03", "ABRIR", false},
	}
	for _, c := range casos {
		ok, motivo := Permitido(mensagens.ComandoAtuacao{AtuadorID: c.atuador, EstadoDesejado: c.estado}, atuadores)
		if ok != c.ok || (!ok && motivo == "") {
			t.Errorf("%s/%s: %v (%q), queria %v", c.atuador, c.estado, ok, motivo, c.ok)
		}
	}
}
