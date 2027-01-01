package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// correrSemEspera corre o simulador de ponta a ponta, com ficheiro de saída, e devolve o ficheiro e o resumo.
func correrSemEspera(t *testing.T, semente uint64) (saida, resumo []byte) {
	t.Helper()
	dir := t.TempDir()
	cfg := Configuracao{
		Topologia:    topologiaRef,
		Cenario:      cenarioDemo,
		Semente:      semente,
		Velocidade:   1,
		Transporte:   "ficheiro",
		Saida:        filepath.Join(dir, "eventos.jsonl"),
		SaidaResumo:  filepath.Join(dir, "resumo.json"),
		PortaEscalas: 0, // porta livre, para não colidir com outra execução
		SemEspera:    true,
	}
	b := &servico.Base{Log: logSilencioso(), Metricas: metricas.Novo(), Relogio: relogio.Real()}
	if err := correr(context.Background(), b, cfg); err != nil {
		t.Fatalf("correr: %v", err)
	}
	s, err := os.ReadFile(cfg.Saida)
	if err != nil {
		t.Fatal(err)
	}
	r, err := os.ReadFile(cfg.SaidaResumo)
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

func TestDeterminismoDePontaAPonta(t *testing.T) {
	a, ra := correrSemEspera(t, 42)
	b, rb := correrSemEspera(t, 42)
	if !bytes.Equal(a, b) {
		t.Fatal("ficheiros de saída com a semente 42 não são iguais byte a byte")
	}
	if !bytes.Equal(ra, rb) {
		t.Fatal("resumos com a semente 42 não são iguais byte a byte")
	}
	c, _ := correrSemEspera(t, 43)
	if bytes.Equal(a, c) {
		t.Fatal("a semente 43 devia produzir um ficheiro diferente")
	}
	if len(a) == 0 {
		t.Fatal("ficheiro de saída vazio")
	}
}

func TestLerConfiguracaoPorOmissao(t *testing.T) {
	c, err := lerConfiguracao(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Semente != 42 || c.Velocidade != 1 || c.Transporte != "http" || c.Destino != "http://localhost:8081" ||
		c.PortaEscalas != 8090 || c.SemEspera {
		t.Fatalf("omissões erradas: %+v", c)
	}
}

func TestLerConfiguracaoRejeitaValoresInvalidos(t *testing.T) {
	casos := map[string][]string{
		"transporte desconhecido": {"--transporte", "tcp"},
		"velocidade zero":         {"--velocidade", "0"},
		"semente negativa":        {"--semente", "-1"},
		"inicio mal formado":      {"--inicio", "ontem"},
	}
	for nome, args := range casos {
		if _, err := lerConfiguracao(args); err == nil {
			t.Errorf("%s: devia dar erro", nome)
		}
	}
}

func TestLerConfiguracaoAceitaInicioEmUTC(t *testing.T) {
	c, err := lerConfiguracao([]string{"--inicio", "2026-12-18T09:00:00+01:00", "--transporte", "ficheiro"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Inicio.Hour() != 8 || c.Inicio.Location().String() != "UTC" {
		t.Fatalf("inicio = %v; esperado 08:00 UTC", c.Inicio)
	}
}
