package alocacao

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Cenário demo: S010 EM_CURSO no CAIS03 dos 1 aos 4 min, que não sai; S011 ATIVA no CAIS03 com início aos 8.
// Com um horizonte de 2 min, o conflito aparece quando S011 entra no horizonte (aos 6) e não antes.
func TestDetetarConflitosDemo(t *testing.T) {
	s011 := Reserva{AtribuicaoID: "A11", EspacoID: "CAIS03", Inicio: min(8), Fim: min(12), Estado: mensagens.AtribuicaoAtiva}
	ocup := map[string]bool{"CAIS03": true}
	h := 2 * time.Minute

	// Aos 3 min, S010 ainda está dentro do prazo: não há conflito.
	emCurso := Reserva{AtribuicaoID: "A10", EspacoID: "CAIS03", Inicio: min(1), Fim: min(4), Estado: mensagens.AtribuicaoEmCurso}
	if c := DetetarConflitos(min(3), 10*time.Minute, []Reserva{emCurso, s011}, ocup); len(c) != 0 {
		t.Fatalf("aos 3 min, S010 cobre o CAIS03: %+v", c)
	}
	// Depois dos 4 min, S010 terminou por prazo (TERMINADA, já não é reserva) mas o cais continua ocupado.
	casos := []struct {
		minuto   int
		conflito bool
	}{{5, false}, {7, true}, {8, true}}
	for _, c := range casos {
		got := DetetarConflitos(min(c.minuto), h, []Reserva{s011}, ocup)
		if (len(got) == 1) != c.conflito {
			t.Errorf("minuto %d: %+v, conflito esperado: %v", c.minuto, got, c.conflito)
		}
		if len(got) == 1 && (got[0].Atribuicao.AtribuicaoID != "A11" || got[0].EspacoID != "CAIS03" || got[0].Motivo != MotivoOcupado) {
			t.Errorf("minuto %d: conflito %+v", c.minuto, got[0])
		}
	}
	// Uma EM_CURSO com o prazo já passado não cobre o cais (a viatura não saiu à hora).
	if got := DetetarConflitos(min(7), h, []Reserva{emCurso, s011}, ocup); len(got) != 1 {
		t.Fatalf("EM_CURSO fora de prazo não devia cobrir: %+v", got)
	}
}

func TestDetetarConflitosCasos(t *testing.T) {
	ativa := func(id, espaco string, de, ate int) Reserva {
		return Reserva{AtribuicaoID: id, EspacoID: espaco, Inicio: min(de), Fim: min(ate), Estado: mensagens.AtribuicaoAtiva}
	}
	h := 10 * time.Minute
	if got := DetetarConflitos(t0, h, []Reserva{ativa("A", "CAIS01", 5, 10)}, map[string]bool{}); len(got) != 0 {
		t.Errorf("cais livre: %+v", got)
	}
	if got := DetetarConflitos(t0, h, []Reserva{ativa("A", "CAIS01", 30, 40)}, map[string]bool{"CAIS01": true}); len(got) != 0 {
		t.Errorf("fora do horizonte: %+v", got)
	}
	if got := DetetarConflitos(t0, h, []Reserva{ativa("A", "CAIS01", -20, -5)}, map[string]bool{"CAIS01": true}); len(got) != 0 {
		t.Errorf("atribuição já acabada: %+v", got)
	}
	prop := Reserva{AtribuicaoID: "P", EspacoID: "CAIS01", Inicio: min(5), Fim: min(10), Estado: mensagens.AtribuicaoProposta}
	if got := DetetarConflitos(t0, h, []Reserva{prop}, map[string]bool{"CAIS01": true}); len(got) != 0 {
		t.Errorf("uma proposta não é conflito: %+v", got)
	}
	// Ordem: por início e depois por id.
	got := DetetarConflitos(t0, h, []Reserva{ativa("B", "CAIS02", 5, 9), ativa("C", "CAIS01", 3, 9), ativa("A", "CAIS03", 5, 9)},
		map[string]bool{"CAIS01": true, "CAIS02": true, "CAIS03": true})
	if len(got) != 3 || got[0].Atribuicao.AtribuicaoID != "C" || got[1].Atribuicao.AtribuicaoID != "A" || got[2].Atribuicao.AtribuicaoID != "B" {
		t.Errorf("ordem: %+v", got)
	}
}

// Realocação: prefere um cais equivalente ao original mesmo com mais folga; sem equivalente livre, a regra normal.
func TestEscolherRealocacao(t *testing.T) {
	tipos := []mensagens.TipoViatura{mensagens.ViaturaUrbano, mensagens.ViaturaInterurbano}
	espacos := []Espaco{
		{ID: "C3", Tipo: mensagens.EspacoCais, Zona: "N", ComprimentoMax: 15, Tipos: tipos, Operacional: mensagens.OperacionalAtivo},
		{ID: "C4", Tipo: mensagens.EspacoCais, Zona: "N", ComprimentoMax: 15, Tipos: []mensagens.TipoViatura{mensagens.ViaturaInterurbano, mensagens.ViaturaUrbano}, Operacional: mensagens.OperacionalAtivo},
		{ID: "C7", Tipo: mensagens.EspacoCais, Zona: "N", ComprimentoMax: 13, Tipos: []mensagens.TipoViatura{mensagens.ViaturaUrbano}, Operacional: mensagens.OperacionalAtivo},
	}
	agora := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p := Pedido{ServicoID: "S", TipoViatura: mensagens.ViaturaUrbano, Comprimento: 12, Inicio: agora.Add(5 * time.Minute),
		Fim: agora.Add(10 * time.Minute), Preferido: "C3"}
	if id, ok := EscolherRealocacao(p, "C3", espacos, nil, map[string]bool{}, agora, nil); !ok || id != "C4" {
		t.Fatalf("equivalente: %q %v", id, ok)
	}
	if id, ok := EscolherRealocacao(p, "C3", espacos, nil, map[string]bool{}, agora, map[string]bool{"C4": true}); !ok || id != "C7" {
		t.Fatalf("sem equivalente: %q %v", id, ok)
	}
	if _, ok := EscolherRealocacao(p, "C3", espacos, nil, map[string]bool{}, agora, map[string]bool{"C4": true, "C7": true}); ok {
		t.Fatal("nunca devolve o original")
	}
}
