//go:build integracao

package integracao

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TestReinicioC2: o C2 é parado, chegam eventos enquanto está parado, e ao arrancar retoma de onde ia, sem
// reaplicar o que já tinha aplicado (passo 8 do cenário de demonstração).
func TestReinicioC2(t *testing.T) {
	amb.garantirLivre(t, "LUG030")
	amb.garantirLivre(t, "LUG031")
	antes := amb.novoID("T36REI")
	amb.enviar(t, eventoSensor(antes, "SENSOR-LUG030", "LUG030", mensagens.EventoOcupacao, agora()))
	esperarAte(t, 20*time.Second, "LUG030 OCUPADO antes da paragem", func() bool {
		return amb.espacoCom(t, "LUG030", mensagens.EspacoOcupado, antes)
	})

	amb.compose(t, nil, "stop", "c2-estado-virtual")
	t.Cleanup(func() { amb.compose(t, nil, "up", "-d", "--no-deps", "--wait", "c2-estado-virtual") }) // se falhar a meio

	parado1 := amb.novoID("T36REI")
	parado2 := amb.novoID("T36REI")
	amb.enviar(t,
		eventoSensor(parado1, "SENSOR-LUG030", "LUG030", mensagens.EventoLibertacao, agora()),
		eventoSensor(parado2, "SENSOR-LUG031", "LUG031", mensagens.EventoOcupacao, agora()))
	// O C1 publica-os em eventos-validados; com o C2 parado, ninguém os aplica.
	esperarAte(t, 20*time.Second, "eventos enviados com o C2 parado ainda por aplicar", func() bool {
		return amb.espacoCom(t, "LUG030", mensagens.EspacoOcupado, antes) &&
			amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id IN (?, ?)", parado1, parado2) == 0
	})

	amb.compose(t, nil, "start", "c2-estado-virtual")
	esperarAte(t, 90*time.Second, "o C2 aplicou, ao arrancar, os eventos que chegaram com ele parado", func() bool {
		return amb.espacoCom(t, "LUG030", mensagens.EspacoLivre, parado1) &&
			amb.espacoCom(t, "LUG031", mensagens.EspacoOcupado, parado2)
	})
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id IN (?, ?, ?)",
		antes, parado1, parado2); n != 3 {
		t.Errorf("evento_processado: %d linhas para os 3 eventos, esperava 3", n)
	}
	// Reaplicar o primeiro evento teria gerado uma anomalia DUPLICADO no C2.
	if m := amb.anomaliasDoEvento(t, "SENSOR-LUG030", antes); len(m) != 0 {
		t.Errorf("o evento anterior à paragem foi reprocessado: anomalias %v", m)
	}
}

// TestReconstrucao: apagar e reconstruir a projeção do C2 a partir de eventos-validados dá o mesmo estado (T19).
// O C2 arranca com RECONSTRUIR=true (o compose.teste.yaml passa a variável) e depois volta ao arranque normal.
func TestReconstrucao(t *testing.T) {
	antes := amb.exportarEstado(t)
	if antes == "" {
		t.Fatal("a projeção do estado está vazia")
	}
	amb.compose(t, []string{"RECONSTRUIR=true", "CONFIRMAR_RECONSTRUCAO=sim"},
		"up", "-d", "--no-deps", "--wait", "c2-estado-virtual")
	t.Cleanup(func() {
		amb.compose(t, []string{"RECONSTRUIR=false", "CONFIRMAR_RECONSTRUCAO="},
			"up", "-d", "--no-deps", "--wait", "c2-estado-virtual")
	})
	// O C2 só fica pronto (healthy) depois de reconstruir.
	depois := amb.exportarEstado(t)
	if antes != depois {
		t.Errorf("a projeção reconstruída é diferente:\n--- antes\n%s\n--- depois\n%s", antes, depois)
	}
	n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.estado_espaco")
	t.Logf("projeção reconstruída igual à anterior (%d espaços)", n)
}
