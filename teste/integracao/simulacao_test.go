//go:build integracao

package integracao

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TestSimulacaoIsoladaEReproduzivel (T35): fotografia, dois cenários, execução repetida e comparação, pela API.
// RNF11: as duas execuções dão as mesmas métricas. RNF10: o estado e as alocações reais ficam iguais.
func TestSimulacaoIsoladaEReproduzivel(t *testing.T) {
	// Dez serviços daqui a uma hora, fora do horizonte do C4: aparecem na fotografia e não mexem no terminal real.
	base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	for i := range 10 {
		preferido := fmt.Sprintf("CAIS%02d", 1+i%3)
		chegada := base.Add(time.Duration(i) * 2 * time.Minute)
		amb.publicarEscala(t, mensagens.Escala{ServicoID: amb.novoID("T35"), TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
			EspacoPreferido: &preferido, ChegadaPrevista: chegada, PartidaPrevista: chegada.Add(15 * time.Minute), RecebidaEm: time.Now().UTC()})
	}
	antes := estadoReal(t)

	pedir := func(metodo, caminho string, corpo any, estado int, destino any) {
		t.Helper()
		s, b, err := amb.pedir(metodo, caminho, corpo)
		if err != nil || s != estado {
			t.Fatalf("%s %s: %d %s %v, esperado %d", metodo, caminho, s, b, err, estado)
		}
		if destino != nil {
			if err := json.Unmarshal(b, destino); err != nil {
				t.Fatal(err)
			}
		}
	}
	var ref struct {
		ID      string `json:"referencia_id"`
		Cais    int    `json:"cais"`
		Escalas int    `json:"escalas"`
	}
	pedir(http.MethodPost, "/api/simulacoes/referencias", map[string]any{"nome": "Teste T35"}, http.StatusCreated, &ref)
	if ref.Cais != 12 || ref.Escalas < 10 {
		t.Fatalf("referência: %+v", ref)
	}
	type cenario struct {
		ID        string `json:"cenario_id"`
		Estado    string `json:"estado"`
		Resultado *struct {
			ID         int64              `json:"resultado_id"`
			Metricas   map[string]float64 `json:"metricas"`
			Comparacao map[string]float64 `json:"comparacao"`
		} `json:"resultado"`
	}
	criar := func(nome string, params map[string]any) string {
		t.Helper()
		var c cenario
		pedir(http.MethodPost, "/api/simulacoes", map[string]any{"nome": nome, "referencia_id": ref.ID, "semente": 42, "parametros": params}, http.StatusCreated, &c)
		return c.ID
	}
	executar := func(id string, anterior int64) cenario {
		t.Helper()
		pedir(http.MethodPost, "/api/simulacoes/"+id+"/executar", nil, http.StatusAccepted, nil)
		var c cenario
		esperarAte(t, 20*time.Second, "resultado do cenário "+id, func() bool {
			pedir(http.MethodGet, "/api/simulacoes/"+id, nil, http.StatusOK, &c)
			return c.Estado == "CONCLUIDO" && c.Resultado != nil && c.Resultado.ID > anterior
		})
		return c
	}
	neutro := criar("Normal", map[string]any{"duracao": "2h"})
	cheio := criar("Cheio", map[string]any{"duracao": "2h", "multiplicador_chegadas": 3, "espacos_fechados": []string{"CAIS01"},
		"atraso_partida_prob": 0.3, "atraso_partida_medio": "10m"})
	n := executar(neutro, 0)
	if m := n.Resultado.Metricas; m["servidos"] < 10 || m["nao_servidos"] != 0 || n.Resultado.Comparacao != nil {
		t.Errorf("cenário normal: %+v", n.Resultado)
	}
	c1 := executar(cheio, 0)
	c2 := executar(cheio, c1.Resultado.ID)
	if !reflect.DeepEqual(c1.Resultado.Metricas, c2.Resultado.Metricas) {
		t.Errorf("a mesma semente deu métricas diferentes (RNF11):\n%v\n%v", c1.Resultado.Metricas, c2.Resultado.Metricas)
	}
	if c2.Resultado.Comparacao["servidos"] != c2.Resultado.Metricas["servidos"]-n.Resultado.Metricas["servidos"] {
		t.Errorf("comparação com o cenário normal: %v", c2.Resultado.Comparacao)
	}
	var comp struct {
		MesmaReferencia bool `json:"mesma_referencia"`
		Metricas        map[string]struct{ A, B, Absoluta float64 }
	}
	pedir(http.MethodGet, "/api/simulacoes/comparacao?a="+neutro+"&b="+cheio, nil, http.StatusOK, &comp)
	if m := comp.Metricas["servidos"]; !comp.MesmaReferencia || m.A != n.Resultado.Metricas["servidos"] || m.B != c2.Resultado.Metricas["servidos"] {
		t.Errorf("comparação: %+v", comp)
	}
	pedir(http.MethodPost, "/api/simulacoes", map[string]any{"nome": "Mau", "referencia_id": ref.ID, "semente": 1,
		"parametros": map[string]any{"espacos_fechados": []string{"CAIS99"}}}, http.StatusBadRequest, nil)
	pedir(http.MethodPost, "/api/simulacoes/NADA/executar", nil, http.StatusNotFound, nil)

	if depois := estadoReal(t); depois != antes {
		t.Errorf("a simulação alterou o estado real (RNF10):\nantes:  %s\ndepois: %s", antes, depois)
	}
}

// estadoReal resume o que a simulação nunca pode mudar: estado dos espaços, ocupação do parque, eventos e atribuições.
func estadoReal(t *testing.T) string {
	t.Helper()
	var s string
	if err := amb.bd.QueryRow(`SELECT CONCAT_WS('|',
		(SELECT CONCAT(COUNT(*), ':', SUM(CRC32(CONCAT_WS(',', espaco_id, estado_atual, IFNULL(ultimo_evento_id, ''))))) FROM estado_virtual.estado_espaco),
		(SELECT GROUP_CONCAT(CONCAT(parque_id, ocupados) ORDER BY parque_id) FROM estado_virtual.ocupacao_parque),
		(SELECT COUNT(*) FROM estado_virtual.evento_processado),
		(SELECT COUNT(*) FROM alocacao.atribuicao))`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}
