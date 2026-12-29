package main

import (
	"strings"
	"testing"
	"time"
)

func TestResumirPercentisPeloPontoMaisProximo(t *testing.T) {
	var a []time.Duration
	for i := 100; i >= 1; i-- { // 1..100 ms, por ordem inversa
		a = append(a, time.Duration(i)*time.Millisecond)
	}
	r := resumir(a)
	if r.N != 100 || r.P50 != 50*time.Millisecond || r.P95 != 95*time.Millisecond || r.P99 != 99*time.Millisecond || r.Max != 100*time.Millisecond {
		t.Fatalf("resumo: %+v", r)
	}
	if a[0] != 100*time.Millisecond {
		t.Fatal("resumir alterou as amostras")
	}
	if (resumir(nil) != Resumo{}) {
		t.Fatal("sem amostras devia dar um resumo vazio")
	}
	if u := resumir([]time.Duration{7}); u.P50 != 7 || u.P99 != 7 {
		t.Fatalf("uma amostra: %+v", u)
	}
}

// resultadoTipico: o total inclui a janela de 2 s; o C2 acrescenta pouco.
func resultadoTipico() Resultado {
	return Resultado{
		Ambiente: Ambiente{JanelaOrdenacao: 2 * time.Second}, Taxa: 50, Duracao: time.Minute,
		Aceites: 3000, NaBD: 3000,
		Total:   Resumo{N: 3000, P50: 2300 * time.Millisecond, P95: 2500 * time.Millisecond},
		C2:      Resumo{N: 3000, P50: 40 * time.Millisecond, P95: 90 * time.Millisecond},
		Leitura: Resumo{N: 300, P95: 15 * time.Millisecond},
	}
}

func TestObjetivosDescontamAJanelaDeOrdenacao(t *testing.T) {
	o := objetivos(resultadoTipico())
	if len(o) != 5 {
		t.Fatalf("%d objetivos", len(o))
	}
	if o[0].Cumpre || o[0].Nota == "" {
		t.Errorf("o objetivo da T37 (< 1 s) não se cumpre com a janela de 2 s e tem de o explicar: %+v", o[0])
	}
	for _, x := range o[1:] {
		if !x.Cumpre {
			t.Errorf("devia cumprir: %+v", x)
		}
	}
}

func TestPerdidosEObjetivoDeZero(t *testing.T) {
	r := resultadoTipico()
	r.NaBD = 2990
	if r.Perdidos() != 10 || objetivos(r)[4].Cumpre {
		t.Fatalf("perdidos = %d; o objetivo de zero perdidos não pode cumprir", r.Perdidos())
	}
	r.NaBD = 3005 // eventos de outra fonte não dão perdidos negativos
	if r.Perdidos() != 0 {
		t.Fatalf("perdidos = %d", r.Perdidos())
	}
	sem := Resultado{} // sem nada medido, nada cumpre
	for _, x := range objetivos(sem) {
		if x.Cumpre {
			t.Errorf("sem medição não pode cumprir: %+v", x)
		}
	}
}

func TestMarkdownTemAsSeccoesEAsMetricasDosServicos(t *testing.T) {
	r := resultadoTipico()
	r.Metricas = map[string]map[string]any{
		"c2-estado-virtual-1": {"latencia_c9": map[string]any{"n": 10.0, "p50_ms": 12.0, "p95_ms": 30.0, "p99_ms": 40.0, "max_ms": 50.0}},
		"c9-acesso-dados-1":   {"pedidos_estado.registar_transicao": 10.0},
	}
	md := Markdown(r)
	for _, s := range []string{"## 1. Ambiente", "## 2. Objetivos", "## 3. Latências", "## 4. Eventos", "## 5. Onde está o tempo",
		"## 6. Como repetir", "p50 12.0 · p95 30.0", "`pedidos_estado.registar_transicao` | 10", "**não cumpre**", "impossível por construção", "Ida e volta ao C9 (`latencia_c9` do C2): p50 12.0 ms", "cerca de 28.0 ms"} {
		if !strings.Contains(md, s) {
			t.Errorf("o relatório não tem %q", s)
		}
	}
}
