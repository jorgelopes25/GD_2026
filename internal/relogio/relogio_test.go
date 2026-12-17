package relogio

import (
	"testing"
	"time"
)

func TestAvancarDisparaOTickerONumeroCertoDeVezes(t *testing.T) {
	inicio := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	f := NovoFalso(inicio)
	tk := f.NovoTicker(time.Second)
	f.Avancar(3 * time.Second)

	n := 0
	for len(tk.C()) > 0 {
		<-tk.C()
		n++
	}
	if n != 3 {
		t.Fatalf("ticker disparou %d vezes em 3 s com período de 1 s; esperado 3", n)
	}
	if want := inicio.Add(3 * time.Second); !f.Agora().Equal(want) {
		t.Errorf("Agora = %v, esperado %v", f.Agora(), want)
	}
}

func TestTickerPararDeixaDeDisparar(t *testing.T) {
	f := NovoFalso(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tk := f.NovoTicker(time.Second)
	tk.Parar()
	f.Avancar(5 * time.Second)
	if len(tk.C()) != 0 {
		t.Errorf("ticker parado disparou %d vezes", len(tk.C()))
	}
}

func TestAposDisparaSoQuandoOTempoPassa(t *testing.T) {
	inicio := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	f := NovoFalso(inicio)
	c := f.Apos(10 * time.Second)
	f.Avancar(9 * time.Second)
	select {
	case <-c:
		t.Fatal("Apos disparou antes do tempo")
	default:
	}
	f.Avancar(time.Second)
	select {
	case v := <-c:
		if !v.Equal(inicio.Add(10 * time.Second)) {
			t.Errorf("instante do disparo = %v", v)
		}
	default:
		t.Fatal("Apos não disparou ao chegar ao instante")
	}
}

func TestAgoraSempreEmUTC(t *testing.T) {
	local := time.FixedZone("UTC+1", 3600)
	f := NovoFalso(time.Date(2026, 1, 1, 1, 0, 0, 0, local))
	if f.Agora().Location() != time.UTC {
		t.Errorf("Agora não está em UTC: %v", f.Agora().Location())
	}
	if real := Real().Agora(); real.Location() != time.UTC {
		t.Errorf("relógio real não está em UTC")
	}
}
