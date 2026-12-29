package metricas

import (
	"testing"
	"time"
)

func TestPercentisDeUmaSequenciaConhecida(t *testing.T) {
	l := &Latencia{}
	for i := 1; i <= 100; i++ {
		l.Observar(time.Duration(i) * time.Millisecond)
	}
	casos := map[float64]time.Duration{
		50:  50 * time.Millisecond,
		95:  95 * time.Millisecond,
		99:  99 * time.Millisecond,
		100: 100 * time.Millisecond,
	}
	for p, esperado := range casos {
		if obtido := l.Percentil(p); obtido != esperado {
			t.Errorf("p%.0f = %v, esperado %v", p, obtido, esperado)
		}
	}
}

func TestInstantaneoTemContadoresELatencias(t *testing.T) {
	r := Novo()
	r.Contador("recebidos").Inc()
	r.Contador("recebidos").Somar(4)
	l := r.Latencia("pedido")
	l.Observar(10 * time.Millisecond)
	l.Observar(30 * time.Millisecond)

	s := r.Instantaneo()
	if s["recebidos"] != int64(5) {
		t.Errorf("contador = %v", s["recebidos"])
	}
	res, ok := s["pedido"].(map[string]any)
	if !ok {
		t.Fatalf("latência = %T", s["pedido"])
	}
	if res["n"] != 2 || res["max_ms"] != 30.0 || res["p50_ms"] != 10.0 {
		t.Errorf("resumo = %v", res)
	}
}

func TestLatenciaGuardaSoAsUltimasAmostras(t *testing.T) {
	l := &Latencia{}
	for i := 0; i < maxAmostras+500; i++ {
		l.Observar(time.Millisecond)
	}
	l.Observar(time.Second)
	if len(l.amostras) != maxAmostras {
		t.Errorf("guardou %d amostras; limite %d", len(l.amostras), maxAmostras)
	}
	if l.Percentil(100) != time.Second {
		t.Errorf("máximo recente não aparece")
	}
}

func TestPercentilSemAmostrasEZero(t *testing.T) {
	if (&Latencia{}).Percentil(95) != 0 {
		t.Error("percentil sem amostras devia ser 0")
	}
}

func TestValorELidoACadaInstantaneo(t *testing.T) {
	r := Novo()
	n := int64(3)
	r.Valor("clientes", func() int64 { return n })
	if v := r.Instantaneo()["clientes"]; v != int64(3) {
		t.Fatalf("clientes = %v; esperado 3", v)
	}
	n = 1
	if v := r.Instantaneo()["clientes"]; v != int64(1) {
		t.Fatalf("clientes = %v; esperado 1", v)
	}
}
