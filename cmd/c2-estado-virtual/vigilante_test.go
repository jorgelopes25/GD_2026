package main

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func TestClassificar(t *testing.T) {
	desat := 90 * time.Second
	indisp := 300 * time.Second

	tests := []struct {
		nome     string
		agora    time.Time
		ultimo   time.Time
		esperado mensagens.SyncStatus
	}{
		{
			nome:     "evento recente - sincronizado",
			agora:    time.Unix(100, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincSincronizado,
		},
		{
			nome:     "evento há 50s - sincronizado",
			agora:    time.Unix(150, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincSincronizado,
		},
		{
			nome:     "evento há 95s - desatualizado",
			agora:    time.Unix(195, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincDesatualizado,
		},
		{
			nome:     "evento há 290s - desatualizado",
			agora:    time.Unix(390, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincDesatualizado,
		},
		{
			nome:     "evento há 305s - indisponível",
			agora:    time.Unix(405, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincIndisponivel,
		},
		{
			nome:     "evento há 1000s - indisponível",
			agora:    time.Unix(1100, 0),
			ultimo:   time.Unix(100, 0),
			esperado: mensagens.SincIndisponivel,
		},
	}

	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			resultado := Classificar(tt.agora, tt.ultimo, desat, indisp)
			if resultado != tt.esperado {
				t.Errorf("Classificar() = %v, esperado %v", resultado, tt.esperado)
			}
		})
	}
}

func TestVigilanteComRelogioFalso(t *testing.T) {
	desat := 90 * time.Second
	indisp := 300 * time.Second

	t0 := time.Unix(1000, 0)
	rel := relogio.NovoFalso(t0)

	agora := rel.Agora()
	ultimo := t0

	resultado := Classificar(agora, ultimo, desat, indisp)
	if resultado != mensagens.SincSincronizado {
		t.Errorf("No início, esperado SINCRONIZADO, obtive %v", resultado)
	}

	rel.Avancar(85 * time.Second)
	agora = rel.Agora()
	resultado = Classificar(agora, ultimo, desat, indisp)
	if resultado != mensagens.SincSincronizado {
		t.Errorf("Após 85s, esperado SINCRONIZADO, obtive %v", resultado)
	}

	rel.Avancar(10 * time.Second)
	agora = rel.Agora()
	resultado = Classificar(agora, ultimo, desat, indisp)
	if resultado != mensagens.SincDesatualizado {
		t.Errorf("Após 95s, esperado DESATUALIZADO, obtive %v", resultado)
	}

	rel.Avancar(210 * time.Second)
	agora = rel.Agora()
	resultado = Classificar(agora, ultimo, desat, indisp)
	if resultado != mensagens.SincIndisponivel {
		t.Errorf("Após 305s, esperado INDISPONIVEL, obtive %v", resultado)
	}

	ultimo = agora
	resultado = Classificar(agora, ultimo, desat, indisp)
	if resultado != mensagens.SincSincronizado {
		t.Errorf("Após evento chegar, esperado SINCRONIZADO, obtive %v", resultado)
	}
}
