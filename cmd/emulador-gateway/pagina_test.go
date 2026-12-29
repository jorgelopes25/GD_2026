package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func gatewayTeste(falhaPct int) *httptest.Server {
	g := NovoGateway(relogio.Real(), rand.New(rand.NewPCG(1, 0)), falhaPct, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return httptest.NewServer(g.Rotas())
}

func post(t *testing.T, url, corpo string) *http.Response {
	t.Helper()
	r, err := http.Post(url, "application/json", strings.NewReader(corpo))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Body.Close() })
	return r
}

func TestEmuladorGuardaEMostra(t *testing.T) {
	srv := gatewayTeste(0)
	defer srv.Close()
	r := post(t, srv.URL+"/paineis/SINAL-CAIS04", `{"comando_id":"SINAL-CAIS04-3","estado":"ATRIBUIDO","texto":"S011","versao":3}`)
	var lido struct {
		EstadoLido string `json:"estado_lido"`
	}
	if json.NewDecoder(r.Body).Decode(&lido); r.StatusCode != 200 || lido.EstadoLido != "ATRIBUIDO" {
		t.Fatalf("%d %+v", r.StatusCode, lido)
	}
	if r := post(t, srv.URL+"/paineis/SINAL-CAIS04", `{"estado":"ABRIR"}`); r.StatusCode != 400 {
		t.Fatalf("estado inválido: %d", r.StatusCode)
	}
	resp, _ := http.Get(srv.URL + "/paineis")
	var ps []Painel
	json.NewDecoder(resp.Body).Decode(&ps)
	resp.Body.Close()
	if len(ps) != 1 || ps[0].AtuadorID != "SINAL-CAIS04" || ps[0].Texto != "S011" || ps[0].Versao != 3 {
		t.Fatalf("painéis: %+v", ps)
	}
	resp, _ = http.Get(srv.URL + "/")
	html, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(html), "SINAL-CAIS04") || !strings.Contains(string(html), `http-equiv="refresh"`) {
		t.Fatalf("página: %s", html)
	}
}

func TestEmuladorFalhas(t *testing.T) {
	srv := gatewayTeste(100)
	defer srv.Close()
	if r := post(t, srv.URL+"/paineis/SINAL-CAIS01", `{"comando_id":"x","estado":"LIVRE","versao":1}`); r.StatusCode != 503 {
		t.Fatalf("FALHA_PCT 100: %d", r.StatusCode)
	}
	// Com a semente fixa, a sequência de falhas repete-se.
	seq := func() string {
		g := NovoGateway(relogio.Real(), rand.New(rand.NewPCG(1, 0)), 30, 0, slog.New(slog.NewTextHandler(io.Discard, nil)))
		var b strings.Builder
		for range 20 {
			if _, f := g.sortear(); f {
				b.WriteByte('x')
			} else {
				b.WriteByte('.')
			}
		}
		return b.String()
	}
	if a, b := seq(), seq(); a != b || !strings.Contains(a, "x") {
		t.Fatalf("sequências %s %s", a, b)
	}
}
