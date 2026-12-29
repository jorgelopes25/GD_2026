package alocacao

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

var t0 = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func min(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }

func cais(id string, comp float64, tipos ...mensagens.TipoViatura) Espaco {
	if len(tipos) == 0 {
		tipos = []mensagens.TipoViatura{mensagens.ViaturaUrbano, mensagens.ViaturaInterurbano}
	}
	return Espaco{ID: id, Tipo: mensagens.EspacoCais, ComprimentoMax: comp, Tipos: tipos, Operacional: mensagens.OperacionalAtivo}
}

func pedido(preferido string, comp float64, de, ate int) Pedido {
	return Pedido{ServicoID: "S1", TipoViatura: mensagens.ViaturaUrbano, Comprimento: comp, Preferido: preferido, Inicio: min(de), Fim: min(ate)}
}

func TestCompativel(t *testing.T) {
	p := pedido("", 12, 10, 20)
	casos := []struct {
		nome string
		e    Espaco
		quer bool
	}{
		{"cais que serve", cais("CAIS01", 15), true},
		{"comprimento à justa", cais("CAIS01", 12), true},
		{"viatura demasiado comprida", cais("CAIS01", 11.5), false},
		{"sem limite de comprimento", cais("CAIS01", 0), true},
		{"tipo de viatura não aceite", cais("CAIS01", 15, mensagens.ViaturaMini), false},
		{"cais FECHADO", func() Espaco { e := cais("CAIS01", 15); e.Operacional = mensagens.OperacionalFechado; return e }(), false},
		{"cais em MANUTENCAO", func() Espaco { e := cais("CAIS01", 15); e.Operacional = mensagens.OperacionalManutencao; return e }(), false},
		{"lugar de estacionamento", func() Espaco { e := cais("LUG001", 15); e.Tipo = mensagens.EspacoLugar; return e }(), false},
	}
	for _, c := range casos {
		if got := Compativel(c.e, p); got != c.quer {
			t.Errorf("%s: Compativel = %v, queria %v", c.nome, got, c.quer)
		}
	}
}

func TestEscolher(t *testing.T) {
	espacos := []Espaco{cais("CAIS04", 15), cais("CAIS03", 15), cais("CAIS02", 13), cais("CAIS01", 18)}
	casos := []struct {
		nome     string
		p        Pedido
		reservas []Reserva
		ocup     map[string]bool
		excluir  map[string]bool
		quer     string
		ok       bool
	}{
		{nome: "preferido livre fica com o preferido", p: pedido("CAIS03", 12, 10, 20), quer: "CAIS03", ok: true},
		{nome: "sem preferido escolhe o melhor ajuste", p: pedido("", 12, 10, 20), quer: "CAIS02", ok: true},
		{nome: "preferido ocupado agora e chegada para já: melhor ajuste", p: pedido("CAIS03", 12, 2, 20),
			ocup: map[string]bool{"CAIS03": true}, quer: "CAIS02", ok: true},
		{nome: "preferido ocupado agora mas chegada só daqui a 10 min: fica com o preferido", p: pedido("CAIS03", 12, 10, 20),
			ocup: map[string]bool{"CAIS03": true}, quer: "CAIS03", ok: true},
		{nome: "preferido com reserva sobreposta: melhor ajuste", p: pedido("CAIS03", 12, 10, 20),
			reservas: []Reserva{{AtribuicaoID: "A", EspacoID: "CAIS03", Inicio: min(15), Fim: min(25), Estado: mensagens.AtribuicaoAtiva}},
			quer:     "CAIS02", ok: true},
		{nome: "reserva a menos da margem conta como sobreposta", p: pedido("CAIS03", 12, 10, 20),
			reservas: []Reserva{{AtribuicaoID: "A", EspacoID: "CAIS03", Inicio: min(0), Fim: min(8), Estado: mensagens.AtribuicaoAtiva}},
			quer:     "CAIS02", ok: true},
		{nome: "reserva a mais da margem não conta", p: pedido("CAIS03", 12, 10, 20),
			reservas: []Reserva{{AtribuicaoID: "A", EspacoID: "CAIS03", Inicio: min(0), Fim: min(6), Estado: mensagens.AtribuicaoAtiva}},
			quer:     "CAIS03", ok: true},
		{nome: "reservas terminadas, realocadas ou canceladas não contam", p: pedido("CAIS03", 12, 10, 20),
			reservas: []Reserva{
				{AtribuicaoID: "A", EspacoID: "CAIS03", Inicio: min(10), Fim: min(20), Estado: mensagens.AtribuicaoTerminada},
				{AtribuicaoID: "B", EspacoID: "CAIS03", Inicio: min(10), Fim: min(20), Estado: mensagens.AtribuicaoRealocada},
				{AtribuicaoID: "C", EspacoID: "CAIS03", Inicio: min(10), Fim: min(20), Estado: mensagens.AtribuicaoCancelada},
			}, quer: "CAIS03", ok: true},
		{nome: "proposta conta como reserva", p: pedido("CAIS03", 12, 10, 20),
			reservas: []Reserva{{AtribuicaoID: "A", EspacoID: "CAIS03", Inicio: min(10), Fim: min(20), Estado: mensagens.AtribuicaoProposta}},
			quer:     "CAIS02", ok: true},
		{nome: "preferido excluído", p: pedido("CAIS03", 12, 10, 20), excluir: map[string]bool{"CAIS03": true}, quer: "CAIS02", ok: true},
		{nome: "preferido que não existe", p: pedido("CAIS99", 12, 10, 20), quer: "CAIS02", ok: true},
		{nome: "empate no ajuste: menor ID", p: pedido("", 14, 10, 20),
			excluir: map[string]bool{"CAIS02": true}, quer: "CAIS03", ok: true},
		{nome: "nenhum serve", p: pedido("", 20, 10, 20), ok: false},
	}
	for _, c := range casos {
		got, ok := Escolher(c.p, espacos, c.reservas, c.ocup, t0, c.excluir)
		if got != c.quer || ok != c.ok {
			t.Errorf("%s: Escolher = (%q, %v), queria (%q, %v)", c.nome, got, ok, c.quer, c.ok)
		}
	}
}

// A ordem das listas não muda o resultado (o C7 tem de dar o mesmo que o C4).
func TestEscolherDeterministico(t *testing.T) {
	a := []Espaco{cais("CAIS05", 15), cais("CAIS04", 15), cais("CAIS06", 15)}
	b := []Espaco{cais("CAIS06", 15), cais("CAIS05", 15), cais("CAIS04", 15)}
	p := pedido("", 12, 10, 20)
	x, _ := Escolher(p, a, nil, nil, t0, nil)
	y, _ := Escolher(p, b, nil, nil, t0, nil)
	if x != "CAIS04" || y != "CAIS04" {
		t.Fatalf("resultados %q e %q, queria CAIS04 nos dois", x, y)
	}
}

// Cenário de demonstração: S010 no CAIS03 dos 1 aos 4 min, S011 com o CAIS03 preferido dos 8 aos 12 min.
// Os dois ficam no CAIS03 (o atraso de S010 não está na escala); é daí que nasce o conflito da T27.
func TestDemoS010ES011NoCais03(t *testing.T) {
	espacos := []Espaco{cais("CAIS03", 15), cais("CAIS04", 15)}
	s010 := Pedido{ServicoID: "S010", TipoViatura: mensagens.ViaturaUrbano, Comprimento: 12, Preferido: "CAIS03", Inicio: min(1), Fim: min(4)}
	s011 := Pedido{ServicoID: "S011", TipoViatura: mensagens.ViaturaUrbano, Comprimento: 12, Preferido: "CAIS03", Inicio: min(8), Fim: min(12)}
	e1, _ := Escolher(s010, espacos, nil, nil, t0, nil)
	reservas := []Reserva{{AtribuicaoID: "A1", EspacoID: e1, Inicio: s010.Inicio, Fim: s010.Fim, Estado: mensagens.AtribuicaoAtiva}}
	e2, _ := Escolher(s011, espacos, reservas, nil, t0, nil)
	if e1 != "CAIS03" || e2 != "CAIS03" {
		t.Fatalf("S010 → %s, S011 → %s; queria os dois no CAIS03", e1, e2)
	}
}
