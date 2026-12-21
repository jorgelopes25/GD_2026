package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestArranqueComBaseVaziaGravaEPublicaAReferencia(t *testing.T) {
	arm := &armazemFalso{}
	pub := &publicadorFalso{}
	n, err := arrancar(context.Background(), arm, pub, referencia, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	// 1 parque + 54 espaços + 55 fontes + 12 atuadores.
	if len(arm.gravados) != 122 || n != 122 || len(pub.lista()) != 122 {
		t.Fatalf("gravados %d, publicados %d (n=%d); esperado 122", len(arm.gravados), len(pub.lista()), n)
	}
	// O parque é gravado primeiro: as referências dependem dele.
	if arm.gravados[0] != "PARQUE:CCTB" {
		t.Fatalf("primeiro gravado = %s", arm.gravados[0])
	}
}

func TestArranqueComBaseCheiaSoPublicaSemGravar(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	pub := &publicadorFalso{}
	if _, err := arrancar(context.Background(), arm, pub, referencia, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	if len(arm.gravados) != 0 {
		t.Fatalf("com a base cheia não se grava nada; gravou %v", arm.gravados)
	}
	for _, p := range pub.lista() {
		if p.Versao != 1 || p.Removido {
			t.Fatalf("elemento publicado com versão %d (esperado 1)", p.Versao)
		}
	}
}

var _ = acessobd.TopologiaCompleta{}
var _ = mensagens.TopicoConfiguracao
