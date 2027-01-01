package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

var t0 = time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)

func cais(id string) mensagens.Espaco {
	c := 15.0
	return mensagens.Espaco{EspacoID: id, Tipo: mensagens.EspacoCais, Designacao: id, Zona: "NORTE", Capacidade: 1, ComprimentoMaxM: &c,
		TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano}, EstadoOperacional: mensagens.OperacionalAtivo}
}

// escala: chegada e partida em minutos depois de t0.
func escala(id string, chegada, partida float64, preferido string) mensagens.Escala {
	min := func(m float64) time.Time { return t0.Add(time.Duration(m * float64(time.Minute))) }
	e := mensagens.Escala{ServicoID: id, TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12, ChegadaPrevista: min(chegada),
		PartidaPrevista: min(partida), RecebidaEm: t0}
	if preferido != "" {
		e.EspacoPreferido = &preferido
	}
	return e
}

func foto(espacos []mensagens.Espaco, ocupados []string, escalas ...mensagens.Escala) Fotografia {
	f := Fotografia{Instante: t0, Espacos: espacos, Estados: map[string]mensagens.EstadoEspaco{}, Escalas: escalas}
	for _, id := range ocupados {
		f.Estados[id] = mensagens.EspacoOcupado
	}
	ordenarEscalas(f.Escalas)
	return f
}

func params(alterar func(*Parametros)) Parametros {
	p := Parametros{Duracao: Duracao(time.Hour), MultiplicadorChegadas: 1, EspacosFechados: []string{}}
	if alterar != nil {
		alterar(&p)
	}
	return p
}

// verificar compara só as métricas indicadas.
func verificar(t *testing.T, m map[string]float64, esperado map[string]float64) {
	t.Helper()
	for nome, v := range esperado {
		if m[nome] != v {
			t.Errorf("%s = %v, esperado %v", nome, m[nome], v)
		}
	}
	if t.Failed() {
		t.Logf("métricas: %v", m)
	}
}

func TestUmCaisDuasChegadasSobrepostasDaUmaEspera(t *testing.T) {
	// A fica das 10 às 20; B chega aos 15, tenta de minuto a minuto e entra aos 20 (a partida de A foi marcada antes
	// da tentativa dos 20). Espera de 5 min, média de 2,5. Ocupado 10 + 10 min em 60.
	m := Simular(foto([]mensagens.Espaco{cais("CAIS01")}, nil, escala("A", 10, 20, "CAIS01"), escala("B", 15, 25, "CAIS01")), params(nil), 1)
	verificar(t, m, map[string]float64{metServidos: 2, metNaoServidos: 0, metEsperaMaxima: 5, metEsperaMedia: 2.5, metPctPreferido: 100,
		metOcupacaoMax: 100, metOcupacaoMedia: 33.33, metConflitos: 0})
}

func TestSemCaisDuranteMeiaHoraNaoEServido(t *testing.T) {
	// A ocupa das 10 às 70. B (15) desiste aos 45. C (41) espera 29 min e entra aos 70.
	m := Simular(foto([]mensagens.Espaco{cais("CAIS01")}, nil, escala("A", 10, 70, ""), escala("B", 15, 25, ""), escala("C", 41, 45, "")), params(nil), 1)
	verificar(t, m, map[string]float64{metServidos: 2, metNaoServidos: 1, metEsperaMaxima: 29})
}

func TestQuemEsperaTemPrioridadeSobreQuemChega(t *testing.T) {
	// O cais fica livre aos 20. B espera desde 19,5 e C chega aos 20,25, antes da tentativa seguinte de B (20,5).
	f := foto([]mensagens.Espaco{cais("CAIS01")}, nil, escala("A", 10, 20, ""), escala("B", 19.5, 29.5, ""), escala("C", 20.25, 21.25, ""))
	// B entra aos 20,25 (0,75 min) e sai aos 30,25. C espera desde 20,25; a fila tenta a cada minuto a partir de 20,5
	// (a tentativa marcada quando B começou a esperar): entra aos 30,5, ao fim de 10,25 min.
	verificar(t, Simular(f, params(nil), 1), map[string]float64{metServidos: 2 + 1, metEsperaMaxima: 10.25, metEsperaMedia: arredondar2((0.75 + 10.25) / 3)})
}

func TestCaisFechadoNaoRecebeNemContaNaCapacidade(t *testing.T) {
	espacos := []mensagens.Espaco{cais("CAIS01"), cais("CAIS02")}
	f := foto(espacos, []string{"CAIS02"}, escala("A", 10, 40, "CAIS02"))
	aberto := Simular(f, params(nil), 1)
	fechado := Simular(f, params(func(p *Parametros) { p.EspacosFechados = []string{"CAIS02"} }), 1)
	// Aberto: o CAIS02 está ocupado sem escala até aos 10; A chega aos 10 e a partida já foi tratada.
	verificar(t, aberto, map[string]float64{metServidos: 1, metPctPreferido: 100, metOcupacaoMax: 50, metOcupacaoMedia: arredondar2(100 * 40.0 / 120)})
	verificar(t, fechado, map[string]float64{metServidos: 1, metPctPreferido: 0, metOcupacaoMax: 100, metOcupacaoMedia: 50, metConflitos: 0})
	tudo := Simular(f, params(func(p *Parametros) { p.EspacosFechados = []string{"CAIS01", "CAIS02"} }), 1)
	verificar(t, tudo, map[string]float64{metServidos: 0, metNaoServidos: 1, metOcupacaoMax: 0, metOcupacaoMedia: 0})
}

func TestConflitoQuandoQuemLaEstaJaDeviaTerSaido(t *testing.T) {
	espacos := []mensagens.Espaco{cais("CAIS01"), cais("CAIS02")}
	// Ocupado sem escala até aos 10: B, aos 5, encontra o preferido ocupado sem explicação e vai para o CAIS02.
	m := Simular(foto(espacos, []string{"CAIS01"}, escala("B", 5, 15, "CAIS01")), params(nil), 1)
	verificar(t, m, map[string]float64{metConflitos: 1, metServidos: 1, metPctPreferido: 0, metEsperaMaxima: 0})
	// Ocupado dentro do horário previsto não é conflito.
	m = Simular(foto(espacos, []string{"CAIS01"}, escala("A", -5, 20, "CAIS01"), escala("B", 5, 15, "CAIS01")), params(nil), 1)
	verificar(t, m, map[string]float64{metConflitos: 0, metServidos: 1, metPctPreferido: 0})
	// Atraso certo na partida de A: B chega depois da hora prevista de saída e o cais continua ocupado.
	f := foto(espacos, nil, escala("A", 5, 10, "CAIS01"), escala("B", 10.001, 20, "CAIS01"))
	m = Simular(f, params(func(p *Parametros) { p.AtrasoPartidaProb, p.AtrasoPartidaMedio = 1, Duracao(time.Hour) }), 1)
	verificar(t, m, map[string]float64{metConflitos: 1, metServidos: 2, metPctPreferido: 50})
}

func fotoGrande() Fotografia {
	var espacos []mensagens.Espaco
	for i := 1; i <= 6; i++ {
		espacos = append(espacos, cais(fmt.Sprintf("CAIS%02d", i)))
	}
	var escalas []mensagens.Escala
	for i := range 60 {
		escalas = append(escalas, escala(fmt.Sprintf("S%03d", i), 1+float64(i)*4, 13+float64(i)*4, fmt.Sprintf("CAIS%02d", 1+i%6)))
	}
	return foto(espacos, []string{"CAIS02", "CAIS05"}, escalas...)
}

// RNF11: byte a byte, também depois de a fotografia passar pela base de dados (JSON).
func TestMesmaSementeMesmoResultado(t *testing.T) {
	f := fotoGrande()
	p := params(func(p *Parametros) {
		p.Duracao, p.MultiplicadorChegadas, p.EspacosFechados = Duracao(4*time.Hour), 1.8, []string{"CAIS02"}
		p.AtrasoPartidaProb, p.AtrasoPartidaMedio = 0.3, Duracao(5*time.Minute)
	})
	correr := func(f Fotografia, semente int64) string {
		b, err := json.Marshal(Simular(f, p, semente))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var lida Fotografia
	if err := json.Unmarshal(b, &lida); err != nil {
		t.Fatal(err)
	}
	primeiro := correr(f, 42)
	for range 5 {
		if outro := correr(lida, 42); outro != primeiro {
			t.Fatalf("a mesma semente deu resultados diferentes:\n%s\n%s", primeiro, outro)
		}
	}
	if correr(f, 43) == primeiro {
		t.Error("sementes diferentes deram o mesmo resultado")
	}
}

func TestMultiplicadorMudaONumeroDeChegadas(t *testing.T) {
	f := fotoGrande()
	chegadas := func(mult float64) float64 {
		total := 0.0
		for s := range int64(200) {
			m := Simular(f, params(func(p *Parametros) { p.Duracao, p.MultiplicadorChegadas = Duracao(4*time.Hour), mult }), s)
			total += m[metServidos] + m[metNaoServidos]
		}
		return total / 200
	}
	// 60 chegadas na escala; a média de 200 sementes tem de ficar perto de 60 × multiplicador.
	for _, mult := range []float64{0.5, 1, 1.5, 3} {
		if c, esperado := chegadas(mult), 60*mult; c < esperado*0.96 || c > esperado*1.04 {
			t.Errorf("multiplicador %v: média de %.1f chegadas, esperado perto de %v", mult, c, esperado)
		}
	}
}

func TestPiorCasoCorreDepressa(t *testing.T) {
	f := fotoGrande()
	f.Escalas = nil
	for i := range 700 {
		f.Escalas = append(f.Escalas, escala(fmt.Sprintf("S%03d", i), 1+float64(i)*2, 13+float64(i)*2, "CAIS01"))
	}
	inicio := time.Now()
	m := Simular(f, params(func(p *Parametros) { p.Duracao, p.MultiplicadorChegadas = Duracao(24*time.Hour), 10 }), 1)
	if d := time.Since(inicio); d > 20*time.Second {
		t.Errorf("24 h com 10× as chegadas demorou %s", d)
	}
	if m[metServidos]+m[metNaoServidos] < 6000 || m[metEsperaMaxima] > 30 {
		t.Errorf("métricas inesperadas: %v", m)
	}
}
