package main

import (
	"testing"
	"time"
)

func TestComparar(t *testing.T) {
	d := Comparar(map[string]float64{"a": 10, "zero": 0, "so_a": 1}, map[string]float64{"a": 12.5, "zero": 3, "so_b": 1})
	if len(d) != 2 || d["a"].Absoluta != 2.5 || *d["a"].Percentual != 25 || d["zero"].Absoluta != 3 || d["zero"].Percentual != nil {
		t.Errorf("diferenças: %+v", d)
	}
}

func TestReferenciaNeutraTemDeSerComparavel(t *testing.T) {
	cen := func(id, ref string, dur time.Duration, mult float64, resultado int64, servidos float64) Cenario {
		c := Cenario{CenarioID: id, ReferenciaID: ref, Parametros: Parametros{Duracao: Duracao(dur), MultiplicadorChegadas: mult}}
		if resultado > 0 {
			c.Resultado = &Resultado{ResultadoID: resultado, Metricas: map[string]float64{metServidos: servidos}}
		}
		return c
	}
	alvo := cen("X", "R1", time.Hour, 2, 9, 50)
	todos := []Cenario{alvo, cen("outra-ref", "R2", time.Hour, 1, 8, 1), cen("outra-duracao", "R1", 2*time.Hour, 1, 7, 2),
		cen("por-executar", "R1", time.Hour, 1, 0, 0), cen("nao-neutro", "R1", time.Hour, 1.5, 6, 3)}
	if d := comparacaoDe(alvo, todos); d != nil {
		t.Errorf("sem referência neutra devia ser nil: %v", d)
	}
	todos = append(todos, cen("neutro-antigo", "R1", time.Hour, 1, 3, 10), cen("neutro", "R1", time.Hour, 1, 5, 20))
	if d := comparacaoDe(alvo, todos); d[metServidos] != 30 {
		t.Errorf("comparação: %v, esperado 30 (face ao neutro mais recente)", d)
	}
}
