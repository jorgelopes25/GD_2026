package main

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func TestOrdenadorAdicionarOuOrdenado(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ord := NovoOrdenador(2*time.Second, rel, log)

	t0 := time.Unix(0, 0)
	ev1 := criarEvento("EVT-01", "CAIS01", t0)
	ev2 := criarEvento("EVT-02", "CAIS01", t0.Add(1*time.Second))
	ev3 := criarEvento("EVT-03", "CAIS01", t0.Add(2*time.Second))

	// Adicionar fora de ordem: 3, 1, 2.
	it1 := Item{Evento: ev1, RecebidoEm: ev1.RecebidoEm}
	it2 := Item{Evento: ev2, RecebidoEm: ev2.RecebidoEm}
	it3 := Item{Evento: ev3, RecebidoEm: ev3.RecebidoEm}

	if ord.Adicionar(ev3, it3) != nil {
		t.Fatal("EVT-03 deveria ser aceite")
	}
	if ord.Adicionar(ev1, it1) != nil {
		t.Fatal("EVT-01 deveria ser aceite")
	}
	if ord.Adicionar(ev2, it2) != nil {
		t.Fatal("EVT-02 deveria ser aceite")
	}

	// Na paragem, libertar tudo deve devolver em ordem: 1, 2, 3.
	eventos := ord.LibertarTudo()
	if len(eventos) != 3 {
		t.Fatalf("esperava 3 eventos, obtive %d", len(eventos))
	}
	if eventos[0].Evento.EventoID != "EVT-01" || eventos[1].Evento.EventoID != "EVT-02" || eventos[2].Evento.EventoID != "EVT-03" {
		t.Fatalf("eventos não em ordem esperada: %s, %s, %s",
			eventos[0].Evento.EventoID, eventos[1].Evento.EventoID, eventos[2].Evento.EventoID)
	}
}

func TestOrdenadorAtrasado(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ord := NovoOrdenador(2*time.Second, rel, log)

	t0 := time.Unix(0, 0)

	// Publicar EVT-03 com timestamp t0+2s.
	ev3 := criarEvento("EVT-03", "CAIS01", t0.Add(2*time.Second))
	it3 := Item{Evento: ev3, RecebidoEm: ev3.RecebidoEm}
	if ord.Adicionar(ev3, it3) != nil {
		t.Fatal("EVT-03 deveria ser aceite")
	}
	ord.ultimoVisto["CAIS01"] = ev3.Timestamp
	ord.ultimoID["CAIS01"] = ev3.EventoID

	// Tentar adicionar EVT-01 com timestamp t0 (atrasado).
	ev1 := criarEvento("EVT-01", "CAIS01", t0)
	it1 := Item{Evento: ev1, RecebidoEm: ev1.RecebidoEm}
	anom := ord.Adicionar(ev1, it1)

	if anom == nil {
		t.Fatal("EVT-01 deveria gerar anomalia FORA_DE_SEQUENCIA")
	}
	if anom.Motivo != mensagens.MotivoForaDeSequencia {
		t.Fatalf("esperava MotivoForaDeSequencia, obtive %v", anom.Motivo)
	}
}

func TestOrdenadorEspacosSeparados(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ord := NovoOrdenador(1*time.Second, rel, log)

	t0 := time.Unix(0, 0)

	// Adicionar eventos para CAIS01 (timestamp t0+2s, fora da janela de libertação).
	ev1_cais01 := criarEvento("EVT-01", "CAIS01", t0.Add(2*time.Second))
	it1 := Item{Evento: ev1_cais01, RecebidoEm: t0.Add(2 * time.Second)}
	if ord.Adicionar(ev1_cais01, it1) != nil {
		t.Fatal("CAIS01 EVT-01 deveria ser aceite")
	}

	// Adicionar eventos para CAIS02 (timestamp t0, dentro da janela).
	ev1_cais02 := criarEvento("EVT-02", "CAIS02", t0)
	it2 := Item{Evento: ev1_cais02, RecebidoEm: t0}
	if ord.Adicionar(ev1_cais02, it2) != nil {
		t.Fatal("CAIS02 EVT-02 deveria ser aceite")
	}

	// Libertar na janela: só CAIS02 deve sair (recebido_em <= agora - janela).
	// Se recebido_em = t0 e janela = 1s, então limite = t0 - 1s = -1s.
	// CAIS02 tem recebido_em = t0, logo t0 <= -1s é falso; não sai.
	// Portanto, vamos avançar o relógio para t0 + 2s, e aí limite = 2s - 1s = 1s.
	// Ambos têm recebido_em em t0 ou t0+2s, ambos <= 1s é falso ou verdadeiro.
	// Deixa-me correição: com agora = t0 + 2s, limite = t0 + 1s.
	// CAIS02: recebido_em = t0 <= t0 + 1s? Sim, deve sair.
	// CAIS01: recebido_em = t0 + 2s <= t0 + 1s? Não, não deve sair.
	agora := t0.Add(2 * time.Second)
	eventos := ord.Libertar(agora)

	if len(eventos) != 1 {
		t.Fatalf("esperava 1 evento (CAIS02), obtive %d", len(eventos))
	}
	if eventos[0].Evento.EspacoID != "CAIS02" {
		t.Fatalf("esperava CAIS02, obtive %s", eventos[0].Evento.EspacoID)
	}

	// CAIS01 ainda está no buffer.
	if ord.buffer["CAIS01"].Len() != 1 {
		t.Fatalf("esperava CAIS01 no buffer, obtive %d eventos", ord.buffer["CAIS01"].Len())
	}
}

func TestOrdenadorDesempate(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ord := NovoOrdenador(1*time.Second, rel, log)

	t0 := time.Unix(0, 0)

	// Adicionar eventos com mesmo timestamp, em ordem "invertida" de evento_id.
	ev_b := criarEvento("EVT-B", "CAIS01", t0)
	ev_a := criarEvento("EVT-A", "CAIS01", t0)

	it_b := Item{Evento: ev_b, RecebidoEm: t0}
	it_a := Item{Evento: ev_a, RecebidoEm: t0}

	if ord.Adicionar(ev_b, it_b) != nil || ord.Adicionar(ev_a, it_a) != nil {
		t.Fatal("eventos deviam ser aceites")
	}

	// LibertarTudo deve devolver em ordem: EVT-A, EVT-B (por evento_id).
	eventos := ord.LibertarTudo()
	if len(eventos) != 2 {
		t.Fatalf("esperava 2 eventos, obtive %d", len(eventos))
	}
	if eventos[0].Evento.EventoID != "EVT-A" || eventos[1].Evento.EventoID != "EVT-B" {
		t.Fatalf("desempate por evento_id falhou: %s, %s",
			eventos[0].Evento.EventoID, eventos[1].Evento.EventoID)
	}
}
