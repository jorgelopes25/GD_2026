package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

var agoraT = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func min_(m int) time.Time { return agoraT.Add(time.Duration(m) * time.Minute) }

// escala com chegada e partida em minutos a partir de agora.
func escala(id string, chegada, partida int) mensagens.Escala {
	return mensagens.Escala{ServicoID: id, TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		ChegadaPrevista: min_(chegada), PartidaPrevista: min_(partida)}
}

func ocupados(n int) map[string]bool {
	m := map[string]bool{}
	for i := 1; i <= 12; i++ {
		m[fmt.Sprintf("CAIS%02d", i)] = i <= n
	}
	return m
}

var horizontesPadrao = []time.Duration{15 * time.Minute, 30 * time.Minute, 60 * time.Minute}

// O exemplo à mão da especificação: 12 cais, 5 ocupados, 4 chegadas em 15 min, 2 partidas → 7 (58%).
func TestPreverExemploAMao(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(5), Escalas: []mensagens.Escala{
		// 2 presentes que partem dentro de 15 min
		escala("P1", -20, 5), escala("P2", -10, 15),
		// 3 presentes que ficam para lá de 1 h
		escala("P3", -30, 90), escala("P4", -30, 90), escala("P5", -30, 90),
		// 4 chegadas em 15 min, que ficam
		escala("C1", 1, 120), escala("C2", 5, 120), escala("C3", 10, 120), escala("C4", 15, 120),
	}}
	p := Prever(e, horizontesPadrao, 0.9)
	if len(p) != 3 {
		t.Fatalf("pontos: %+v", p)
	}
	if p[0].HorizonteMin != 15 || p[0].OcupacaoPrevista != 7 || p[0].Capacidade != 12 || p[0].Taxa != 0.5833 || p[0].RiscoSaturacao {
		t.Fatalf("15 min: %+v; esperado 7/12 = 0.5833 sem risco", p[0])
	}
}

// Com 12 chegadas: 5 + 12 − 2 = 15, limitado a 12, com risco.
func TestPreverLimitadoACapacidadeComRisco(t *testing.T) {
	es := []mensagens.Escala{escala("P1", -20, 5), escala("P2", -10, 15)}
	for i := 0; i < 12; i++ {
		es = append(es, escala(fmt.Sprintf("C%d", i), 1+i, 200))
	}
	p := Prever(Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(5), Escalas: es}, horizontesPadrao, 0.9)
	if p[0].OcupacaoPrevista != 12 || p[0].Taxa != 1 || !p[0].RiscoSaturacao {
		t.Fatalf("15 min: %+v; esperado 12/12 com risco", p[0])
	}
}

func TestPreverHorizontesOrdenadosEIgnoraNaoPositivos(t *testing.T) {
	p := Prever(Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(3)},
		[]time.Duration{60 * time.Minute, 0, 15 * time.Minute, -time.Minute, 30 * time.Minute}, 0.9)
	if len(p) != 3 || p[0].HorizonteMin != 15 || p[1].HorizonteMin != 30 || p[2].HorizonteMin != 60 {
		t.Fatalf("horizontes: %+v", p)
	}
	for _, ponto := range p {
		if ponto.OcupacaoPrevista != 3 {
			t.Fatalf("sem escalas a ocupação mantém-se: %+v", ponto)
		}
	}
}

// Os pontos acumulam: o que chega aos 20 min conta a 30 e a 60, não a 15.
func TestPreverCadaHorizonteContaOSeuIntervalo(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(4), Escalas: []mensagens.Escala{
		escala("C20", 20, 200), escala("C45", 45, 200), escala("P50", -5, 50)}}
	p := Prever(e, horizontesPadrao, 0.9)
	got := []int{p[0].OcupacaoPrevista, p[1].OcupacaoPrevista, p[2].OcupacaoPrevista}
	if fmt.Sprint(got) != "[4 5 5]" {
		t.Fatalf("ocupação por horizonte %v; esperado [4 5 5] (+C20 aos 30, +C45 −P50 aos 60)", got)
	}
}

// Limites dos intervalos: chegada exatamente agora já está presente; chegada exatamente em agora+h conta.
func TestPreverLimitesDoIntervalo(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(0), Escalas: []mensagens.Escala{
		escala("AGORA", 0, 100), // presente (o sensor já o devia ver): não é chegada
		escala("NO_FIM", 15, 100),
		escala("PARTIU", -30, 0), // partiu exatamente agora: não é partida futura
	}}
	p := Prever(e, []time.Duration{15 * time.Minute}, 0.9)
	if p[0].OcupacaoPrevista != 1 {
		t.Fatalf("15 min: %+v; esperado 1 (só NO_FIM)", p[0])
	}
}

// Um serviço que chega e parte dentro do horizonte não fica a ocupar.
func TestPreverChegaEParteDentroDoHorizonte(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(2), Escalas: []mensagens.Escala{escala("RAPIDO", 5, 12)}}
	p := Prever(e, horizontesPadrao, 0.9)
	if p[0].OcupacaoPrevista != 2 {
		t.Fatalf("15 min: %+v; esperado 2 (entra e sai)", p[0])
	}
}

// Com as atribuições EM_CURSO conhecidas, só os presentes de facto contam para as partidas. Um serviço atrasado
// (pela escala já devia estar, mas não está) não conta como partida; como a chegada prevista já passou, também
// não conta como chegada: é uma limitação documentada (o modelo não prevê atrasos).
func TestPreverComPresentesConhecidos(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(1), Escalas: []mensagens.Escala{
		escala("EM_CAIS", -10, 10),  // presente e parte → −1
		escala("ATRASADO", -10, 10), // pela escala já cá estaria, mas não está: a partida não conta
	}, Presentes: map[string]string{"EM_CAIS": "CAIS01"}}
	p := Prever(e, []time.Duration{15 * time.Minute}, 0.9)
	if p[0].OcupacaoPrevista != 0 {
		t.Fatalf("15 min: %+v; esperado 0", p[0])
	}

	// Sem presentes conhecidos, a hipótese da escala conta as duas partidas (e limita a 0).
	e.Presentes = nil
	if p := Prever(e, []time.Duration{15 * time.Minute}, 0.9); p[0].OcupacaoPrevista != 0 {
		t.Fatalf("sem presentes: %+v", p[0])
	}
}

func TestPreverLimiar(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 10, Ocupados: map[string]bool{}}
	for i := 0; i < 9; i++ {
		e.Ocupados[fmt.Sprint(i)] = true
	}
	if p := Prever(e, []time.Duration{15 * time.Minute}, 0.9); !p[0].RiscoSaturacao || p[0].Taxa != 0.9 {
		t.Fatalf("9/10 com limiar 0.9 tem risco: %+v", p[0])
	}
	if p := Prever(e, []time.Duration{15 * time.Minute}, 0.95); p[0].RiscoSaturacao {
		t.Fatalf("9/10 com limiar 0.95 não tem risco: %+v", p[0])
	}
}

func TestPreverSemCaisAtivosNaoPreve(t *testing.T) {
	if p := Prever(Entrada{Agora: agoraT}, horizontesPadrao, 0.9); p != nil {
		t.Fatalf("sem cais ativos: %+v", p)
	}
}

func TestPreverPontosValidos(t *testing.T) {
	e := Entrada{Agora: agoraT, Capacidade: 12, Ocupados: ocupados(12), Escalas: []mensagens.Escala{escala("X", 1, 5)}}
	for _, p := range Prever(e, horizontesPadrao, 0.9) {
		if err := p.Validar(); err != nil {
			t.Fatalf("ponto inválido %+v: %v", p, err)
		}
	}
}
