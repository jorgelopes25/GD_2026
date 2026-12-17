package kafka

import (
	"testing"
	"time"
)

func TestProximoAtrasoDobraAteOMaximo(t *testing.T) {
	atraso := atrasoInicial
	esperados := []time.Duration{200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond,
		1600 * time.Millisecond, 3200 * time.Millisecond, 6400 * time.Millisecond, atrasoMaximo, atrasoMaximo}
	for i, esperado := range esperados {
		atraso = proximoAtraso(atraso)
		if atraso != esperado {
			t.Fatalf("passo %d: atraso = %v, esperado %v", i, atraso, esperado)
		}
	}
}
