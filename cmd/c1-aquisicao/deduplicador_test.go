package main

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// criarEvento cria um EventoValidado de teste.
func criarEvento(eventoID, espacoID string, timestamp time.Time) *mensagens.EventoValidado {
	return &mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{
			EventoID:   eventoID,
			FonteID:    "FONTE-TESTE",
			EspacoID:   espacoID,
			TipoEvento: mensagens.EventoEntrada,
			Timestamp:  timestamp,
		},
		RecebidoEm: timestamp,
		ValidadoEm: timestamp,
	}
}

func TestDeduplicadorVisto(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ded := NovoDeduplicador(10*time.Minute, 1000, rel, reg, log)

	// Primeira vez: não visto.
	if ded.Visto("EVT001") {
		t.Fatal("EVT001 deveria não estar visto")
	}

	// Segunda vez: já visto.
	if !ded.Visto("EVT001") {
		t.Fatal("EVT001 deveria estar visto")
	}

	// Depois do TTL: não visto novamente.
	rel.Avancar(11 * time.Minute)
	if ded.Visto("EVT001") {
		t.Fatal("EVT001 deveria não estar visto após TTL")
	}

	// Terceira vez (dentro do TTL novo): já visto.
	if !ded.Visto("EVT001") {
		t.Fatal("EVT001 deveria estar visto novamente")
	}
}

func TestDeduplicadorLimiteMaximo(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ded := NovoDeduplicador(10*time.Minute, 3, rel, reg, log)

	// Registar 3 eventos.
	if ded.Visto("EVT001") || ded.Visto("EVT002") || ded.Visto("EVT003") {
		t.Fatal("primeiros 3 eventos deviam ser novos")
	}

	// Verificar que estão vistos.
	if !ded.Visto("EVT001") || !ded.Visto("EVT002") || !ded.Visto("EVT003") {
		t.Fatal("EVT001, EVT002, EVT003 deviam estar vistos")
	}

	// Adicionar um quarto (EVT001 deve ser removido por ser o mais antigo).
	if ded.Visto("EVT004") {
		t.Fatal("EVT004 deveria ser novo")
	}

	// EVT001 não deve estar visto (foi removido).
	if ded.Visto("EVT001") {
		t.Fatal("EVT001 deveria estar marcado como novo após remoção")
	}
}

func TestDeduplicadorProcessarDuplicado(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	ded := NovoDeduplicador(10*time.Minute, 1000, rel, reg, log)

	entrada := make(chan Item, 100)
	saida := make(chan Item, 100)
	anomalias := make(chan mensagens.Anomalia, 100)

	ctx := context.Background()
	done := make(chan struct{})
	go func() {
		ded.Processar(ctx, entrada, saida, anomalias)
		close(done)
	}()

	// Enviar um evento (não duplicado).
	ev1 := criarEvento("EVT001", "CAIS01", time.Unix(0, 0))
	entrada <- Item{Bruto: []byte{}, Evento: ev1, RecebidoEm: time.Unix(0, 0)}

	// Enviar o mesmo evento novamente (duplicado).
	ev2 := criarEvento("EVT001", "CAIS01", time.Unix(0, 0))
	entrada <- Item{Bruto: []byte{}, Evento: ev2, RecebidoEm: time.Unix(1, 0)}

	close(entrada)
	<-done

	// Deve ter 1 item na saída (o primeiro) e 1 anomalia (o duplicado).
	if len(saida) != 1 {
		t.Fatalf("esperava 1 item na saída, obtive %d", len(saida))
	}
	if len(anomalias) != 1 {
		t.Fatalf("esperava 1 anomalia (duplicado), obtive %d", len(anomalias))
	}

	anom := <-anomalias
	if anom.Motivo != mensagens.MotivoDuplicado {
		t.Fatalf("esperava anomalia MotivoDuplicado, obtive %v", anom.Motivo)
	}
}
