package main

import (
	"net/http"
	"testing"
	"time"
)

func TestSessaoExpiraAposQuinzeMinutosSemPedidos(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	a.rel.Avancar(14 * time.Minute)
	a.rel.Avancar(time.Minute + time.Second)
	if w := a.pedido(http.MethodGet, "/api/estado", "", c, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("depois de 15 min sem pedidos = %d; esperado 401", w.Code)
	}
}

func TestSessaoNaoExpiraComPedidos(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	for i := 1; i <= 6; i++ {
		a.rel.Avancar(10 * time.Minute)
		if w := a.pedido(http.MethodGet, "/api/estado", "", c, false); w.Code != http.StatusOK {
			t.Fatalf("pedido %d (%d min depois do login) = %d; esperado 200", i, i*10, w.Code)
		}
	}
}

func TestSessaoCacheEvitaIrAoC9EmCadaPedido(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	for i := 0; i < 3; i++ {
		a.rel.Avancar(3 * time.Second)
		a.pedido(http.MethodGet, "/api/estado", "", c, false)
	}
	if n := a.bd.contar("leitura.tocar_sessao"); n != 0 {
		t.Fatalf("dentro dos 10 s da cache: tocar_sessao chamado %d vezes; esperado 0", n)
	}
	a.rel.Avancar(5 * time.Second)
	a.pedido(http.MethodGet, "/api/estado", "", c, false)
	if n := a.bd.contar("leitura.tocar_sessao"); n != 1 {
		t.Fatalf("depois dos 10 s: tocar_sessao chamado %d vezes; esperado 1", n)
	}
}

func TestSessaoGuardaSoOHashDoToken(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	if _, existe := a.bd.sessoes[c.Value]; existe {
		t.Fatal("o token em claro chegou ao C9")
	}
	if _, existe := a.bd.sessoes[hashToken(c.Value)]; !existe {
		t.Fatal("a sessão não foi guardada pelo hash")
	}
}
