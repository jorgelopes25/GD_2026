package main

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

var fimTeste = time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)

func em(hhmm string) time.Time {
	t, err := time.Parse("2006-01-02T15:04", "2026-01-01T"+hhmm)
	if err != nil {
		panic(err)
	}
	return t
}

func ptr(t time.Time) *time.Time { return &t }

// procurar devolve o indicador com o nome e o âmbito, ou falha o teste.
func procurar(t *testing.T, inds []mensagens.Indicador, nome, ambito string) mensagens.Indicador {
	t.Helper()
	for _, i := range inds {
		if i.Nome == nome && i.Ambito == ambito {
			return i
		}
	}
	t.Fatalf("falta o indicador %s|%s", nome, ambito)
	return mensagens.Indicador{}
}

func TestIndicTaxaOcupacaoMeiaJanela(t *testing.T) {
	d := Dados{
		Espacos:  map[string]EspacoInd{"CAIS01": {Tipo: mensagens.EspacoCais, Zona: "NORTE"}},
		Ocupacao: map[string][]Intervalo{"CAIS01": {{Inicio: em("10:15"), Fim: ptr(em("10:45")), Libertado: true, InicioConhecido: true}}},
	}
	inds := Calcular(d, fimTeste, time.Hour, fimTeste)
	for _, ambito := range []string{"TERMINAL", "TIPO:CAIS", "ZONA:NORTE", "ESPACO:CAIS01"} {
		i := procurar(t, inds, IndTaxaOcupacao, ambito)
		if i.Valor != 50 || i.Unidade != "%" {
			t.Errorf("%s: %v %s, esperava 50 %%", ambito, i.Valor, i.Unidade)
		}
		if !i.PeriodoInicio.Equal(em("10:00")) || !i.PeriodoFim.Equal(fimTeste) {
			t.Errorf("%s: período %s–%s", ambito, i.PeriodoInicio, i.PeriodoFim)
		}
	}
}

func TestIndicOcupacaoAbertaContaAteAoFim(t *testing.T) {
	d := Dados{
		Espacos:  map[string]EspacoInd{"LUGAR01": {Tipo: mensagens.EspacoLugar}},
		Ocupacao: map[string][]Intervalo{"LUGAR01": {{Inicio: em("09:30"), InicioConhecido: true}}}, // ocupado desde 09:30
	}
	inds := Calcular(d, fimTeste, time.Hour, fimTeste)
	if v := procurar(t, inds, IndTaxaOcupacao, "TIPO:LUGAR"); v.Valor != 100 || *v.ValorAnterior != 50 || *v.VariacaoPct != 100 {
		t.Errorf("lugar ocupado desde 09:30: %+v", v)
	}
	for _, i := range inds {
		if i.Ambito == "ESPACO:LUGAR01" {
			t.Error("só os cais têm taxa por espaço")
		}
	}
}

func TestIndicPermanenciaMedia(t *testing.T) {
	d := Dados{
		Espacos: map[string]EspacoInd{"CAIS01": {Tipo: mensagens.EspacoCais}, "CAIS02": {Tipo: mensagens.EspacoCais}},
		Ocupacao: map[string][]Intervalo{
			"CAIS01": {{Inicio: em("10:00"), Fim: ptr(em("10:10")), Libertado: true, InicioConhecido: true}},
			"CAIS02": {
				{Inicio: em("10:20"), Fim: ptr(em("10:40")), Libertado: true, InicioConhecido: true},
				{Inicio: em("10:41"), Fim: ptr(em("10:59")), Libertado: false, InicioConhecido: true}, // DESCONHECIDO: não conta
				{Inicio: em("10:59"), InicioConhecido: true},                                          // aberto: não conta
			},
		},
	}
	inds := Calcular(d, fimTeste, time.Hour, fimTeste)
	if p := procurar(t, inds, IndPermanencia, "TIPO:CAIS"); p.Valor != 15 || p.Unidade != "min" {
		t.Errorf("permanência %v %s, esperava 15 min", p.Valor, p.Unidade)
	}
}

func TestIndicVariacaoFaceAJanelaAnterior(t *testing.T) {
	// Janela anterior [09:00, 10:00): 24 min ocupado (40 %); atual [10:00, 11:00): 30 min (50 %).
	d := Dados{
		Espacos: map[string]EspacoInd{"CAIS01": {Tipo: mensagens.EspacoCais}},
		Ocupacao: map[string][]Intervalo{"CAIS01": {
			{Inicio: em("09:10"), Fim: ptr(em("09:34")), Libertado: true, InicioConhecido: true},
			{Inicio: em("10:30"), Fim: ptr(em("11:00")), Libertado: true, InicioConhecido: true},
		}},
	}
	i := procurar(t, Calcular(d, fimTeste, time.Hour, fimTeste), IndTaxaOcupacao, "TERMINAL")
	if i.Valor != 50 || i.ValorAnterior == nil || *i.ValorAnterior != 40 || i.VariacaoPct == nil || *i.VariacaoPct != 25 {
		t.Fatalf("40 %% → 50 %%: %+v", i)
	}
}

func TestIndicVariacaoNulaComAnteriorZero(t *testing.T) {
	d := Dados{Entradas: []time.Time{em("10:30")}}
	i := procurar(t, Calcular(d, fimTeste, time.Hour, fimTeste), IndEntradas, "TERMINAL")
	if i.Valor != 1 || i.ValorAnterior == nil || *i.ValorAnterior != 0 || i.VariacaoPct != nil {
		t.Fatalf("anterior 0: %+v", i)
	}
}

func TestIndicAnomaliasSoAsDezMaioresFontes(t *testing.T) {
	var d Dados
	for f := 0; f < 12; f++ {
		for n := 0; n <= f; n++ { // a fonte f tem f+1 anomalias
			d.Anomalias = append(d.Anomalias, Marca{FonteID: string(rune('A' + f)), Em: em("10:30")})
		}
	}
	inds := Calcular(d, fimTeste, time.Hour, fimTeste)
	fontes := 0
	for _, i := range inds {
		if i.Nome == IndAnomalias && i.Ambito != AmbitoTerminal {
			fontes++
		}
	}
	if fontes != 10 {
		t.Errorf("%d fontes com indicador, esperava 10", fontes)
	}
	procurar(t, inds, IndAnomalias, "FONTE:L") // a maior
	for _, i := range inds {
		if i.Ambito == "FONTE:A" || i.Ambito == "FONTE:B" {
			t.Errorf("%s não está entre as 10 maiores", i.Ambito)
		}
	}
	if v := procurar(t, inds, IndAnomalias, AmbitoTerminal).Valor; v != 78 {
		t.Errorf("total %v, esperava 78", v)
	}
}

// linhaTestdata é uma linha de testdata/janela_pequena.jsonl: o tópico, o tipo do envelope e o payload.
type linhaTestdata struct {
	Topico  string          `json:"topico"`
	Tipo    string          `json:"tipo"`
	Payload json.RawMessage `json:"payload"`
}

// carregarTestdata aplica um ficheiro de eventos a uma janela nova.
func carregarTestdata(t *testing.T, ficheiro string) *Janela {
	t.Helper()
	f, err := os.Open(ficheiro)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	j := NovaJanela()
	s := bufio.NewScanner(f)
	for n := 1; s.Scan(); n++ {
		var l linhaTestdata
		if err := json.Unmarshal(s.Bytes(), &l); err != nil {
			t.Fatalf("linha %d: %v", n, err)
		}
		env, err := mensagens.NovoEnvelope(l.Tipo, "teste", "1", l.Payload, fimTeste)
		if err != nil {
			t.Fatal(err)
		}
		if err := j.Aplicar(l.Topico, env); err != nil {
			t.Fatalf("linha %d (%s): %v", n, l.Topico, err)
		}
	}
	return j
}

// TestIndicFicheiroPequeno confere o cálculo com contas feitas à mão para testdata/janela_pequena.jsonl.
// Janela atual [10:00, 11:00), anterior [09:00, 10:00).
//
//	CAIS01 (NORTE): LIVRE 08:50, OCUPADO 09:30–09:50, 10:10–10:40, desde 10:45 → atual 45 min, anterior 20 min
//	CAIS02 (NORTE): OCUPADO quando foi visto (08:55) até 10:20 → atual 20, anterior 60; sem permanência (início
//	                desconhecido)
//	LUGAR01 (SUL):  OCUPADO 10:00, DESCONHECIDO 10:30 → atual 30, anterior 0; sem permanência
//	ACESSO-N não é cais nem lugar; estado_parque é ignorado.
//	Entradas E1 09:15 | E2 10:05 (repetida), E3 10:06, E4 10:59:59 → 3 e 1; saídas S1 10:30 (S2 às 11:00 fica fora) → 1 e 0
//	Atribuições A1 09:40 | A2 10:10 (republicada 10:12) → 1 e 1
//	Realocações: P1 confirmada (substitui A1) às 10:20; P2 cancelada e A1 realocada não contam → 1 e 0
//	Anomalias: SENSOR-1 09:20 | SENSOR-1 ×3 (uma repetida), SENSOR-2 ×1, sem fonte ×1 → 5 e 1
func TestIndicFicheiroPequeno(t *testing.T) {
	j := carregarTestdata(t, "testdata/janela_pequena.jsonl")
	inds := Calcular(j.Copia(), fimTeste, time.Hour, fimTeste)

	nulo := -1.0 // marca de variação nula
	esperados := []struct {
		nome, ambito              string
		valor, anterior, variacao float64
	}{
		{IndTaxaOcupacao, "TERMINAL", 52.78, 44.44, 18.77},     // 95/180 e 80/180
		{IndTaxaOcupacao, "TIPO:CAIS", 54.17, 66.67, -18.75},   // 65/120 e 80/120
		{IndTaxaOcupacao, "TIPO:LUGAR", 50, 0, nulo},           // 30/60
		{IndTaxaOcupacao, "ZONA:NORTE", 54.17, 66.67, -18.75},  // os dois cais
		{IndTaxaOcupacao, "ZONA:SUL", 50, 0, nulo},             // o lugar
		{IndTaxaOcupacao, "ESPACO:CAIS01", 75, 33.33, 125.02},  // 45/60 e 20/60
		{IndTaxaOcupacao, "ESPACO:CAIS02", 33.33, 100, -66.67}, // 20/60 e 60/60
		{IndPermanencia, "TIPO:CAIS", 30, 20, 50},              // CAIS01: 10:10–10:40 e 09:30–09:50
		{IndEntradas, "TERMINAL", 3, 1, 200},
		{IndSaidas, "TERMINAL", 1, 0, nulo},
		{IndAtribuicoes, "TERMINAL", 1, 1, 0},
		{IndRealocacoes, "TERMINAL", 1, 0, nulo},
		{IndAnomalias, "TERMINAL", 5, 1, 400},
		{IndAnomalias, "FONTE:SENSOR-1", 3, 1, 200},
		{IndAnomalias, "FONTE:SENSOR-2", 1, 0, nulo},
	}
	if len(inds) != len(esperados) {
		for _, i := range inds {
			t.Logf("%s|%s = %v", i.Nome, i.Ambito, i.Valor)
		}
		t.Fatalf("%d indicadores, esperava %d", len(inds), len(esperados))
	}
	for _, e := range esperados {
		i := procurar(t, inds, e.nome, e.ambito)
		if i.Valor != e.valor {
			t.Errorf("%s|%s = %v, esperava %v", e.nome, e.ambito, i.Valor, e.valor)
		}
		if i.ValorAnterior == nil || *i.ValorAnterior != e.anterior {
			t.Errorf("%s|%s: anterior %v, esperava %v", e.nome, e.ambito, i.ValorAnterior, e.anterior)
		}
		switch {
		case e.variacao == nulo && i.VariacaoPct != nil:
			t.Errorf("%s|%s: variação %v, esperava nula", e.nome, e.ambito, *i.VariacaoPct)
		case e.variacao != nulo && (i.VariacaoPct == nil || *i.VariacaoPct != e.variacao):
			t.Errorf("%s|%s: variação %v, esperava %v", e.nome, e.ambito, i.VariacaoPct, e.variacao)
		}
		if err := i.Validar(); err != nil {
			t.Errorf("%s|%s inválido: %v", e.nome, e.ambito, err)
		}
	}
}
