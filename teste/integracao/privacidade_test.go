//go:build integracao

package integracao

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TestPrivacidadeEExportacao (T34, RNF05): uma viatura em claro à entrada do C1 não aparece na base de dados, nas
// anomalias nem no ficheiro exportado, e a exportação e a descarga ficam auditadas com o utilizador.
func TestPrivacidadeEExportacao(t *testing.T) {
	amb.garantirLivre(t, "LUG016")
	inicio := time.Now().UTC().Add(-time.Minute)
	matricula := "V-" + amb.novoID("T34")
	id, desconhecido := amb.novoID("T34MOV"), amb.novoID("T34SD")
	ev := eventoSensor(id, "SENSOR-LUG016", "LUG016", mensagens.EventoOcupacao, agora())
	ev["viatura_id"] = matricula
	mau := eventoSensor(desconhecido, "SENSOR-T34", "LUG016", mensagens.EventoOcupacao, agora())
	mau["viatura_id"] = matricula
	amb.enviar(t, ev, mau)
	esperarAte(t, 20*time.Second, "LUG016 OCUPADO pelo evento "+id, func() bool {
		return amb.espacoCom(t, "LUG016", mensagens.EspacoOcupado, id)
	})
	esperarAte(t, 20*time.Second, "anomalia do evento "+desconhecido, func() bool {
		return len(amb.anomaliasDoEvento(t, "SENSOR-T34", desconhecido)) > 0
	})
	for _, a := range amb.anomalias(t, "SENSOR-T34") {
		if strings.Contains(string(a.PayloadOriginal), matricula) {
			t.Errorf("a anomalia guarda a viatura em claro: %s", a.PayloadOriginal)
		}
	}
	if n := amb.contar(t, `SELECT COUNT(*) FROM estado_virtual.evento_processado
		WHERE evento_id = ? AND REGEXP_LIKE(viatura_id, '^P-[0-9a-f]{16}$')`, id); n != 1 {
		t.Errorf("o evento %s devia estar gravado com pseudónimo", id)
	}

	for _, formato := range []string{"CSV", "JSON"} {
		estado, corpo, err := amb.pedir(http.MethodPost, "/api/exportacoes", map[string]any{"tipo": "MOVIMENTOS", "formato": formato,
			"desde": inicio, "ate": time.Now().UTC().Add(time.Minute)})
		var r struct {
			ID     string `json:"exportacao_id"`
			Linhas int    `json:"linhas"`
		}
		if err != nil || estado != http.StatusCreated || json.Unmarshal(corpo, &r) != nil || r.ID == "" {
			t.Fatalf("exportar %s: %d %s %v", formato, estado, corpo, err)
		}
		estado, corpo, err = amb.pedir(http.MethodGet, "/api/exportacoes/"+r.ID+"/ficheiro", nil)
		if err != nil || estado != http.StatusOK {
			t.Fatalf("descarregar %s: %d %s %v", formato, estado, corpo, err)
		}
		texto := string(corpo)
		if strings.Contains(texto, matricula) || !strings.Contains(texto, id) || !regexp.MustCompile(`P-[0-9a-f]{16}`).MatchString(texto) {
			t.Errorf("%s: esperado o evento %s com pseudónimo e sem %s", formato, id, matricula)
		}
		linhas := 0
		if formato == "CSV" {
			l, err := csv.NewReader(strings.NewReader(texto)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			linhas = len(l) - 1
		} else {
			var l []map[string]any
			if err := json.Unmarshal(corpo, &l); err != nil {
				t.Fatal(err)
			}
			linhas = len(l)
		}
		if linhas != r.Linhas {
			t.Errorf("%s: %d linhas no ficheiro, %d na resposta", formato, linhas, r.Linhas)
		}
		if n := amb.contar(t, `SELECT COUNT(*) FROM indicadores.auditoria_exportacao WHERE exportacao_id = ? AND utilizador = ?
			AND acao IN ('CRIADA','DESCARREGADA')`, r.ID, amb.utilizador); n != 2 {
			t.Errorf("%s: %d registos de auditoria, esperados 2", formato, n)
		}
	}
	if estado, _, _ := amb.pedir(http.MethodGet, "/api/exportacoes/..%2F..%2Fetc%2Fpasswd/ficheiro", nil); estado != http.StatusBadRequest {
		t.Errorf("id com ../ = %d, esperado 400", estado)
	}
}
