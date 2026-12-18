package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// pedidoEscalas faz GET ao handler com os parâmetros dados e devolve a resposta.
func pedidoEscalas(t *testing.T, p *Plano, agora time.Time, consulta url.Values) *httptest.ResponseRecorder {
	t.Helper()
	mux := novoMuxEscalas(p, relogio.NovoFalso(agora), NovosContadores())
	alvo := "/escalas"
	if len(consulta) > 0 {
		alvo += "?" + consulta.Encode()
	}
	r := httptest.NewRequest(http.MethodGet, alvo, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestEscalasFiltroDesdeInclusivoAteExclusivo(t *testing.T) {
	p := planoSemFalhas(t)
	// Chegadas do demo: S010 1m, S020 2m, S021 3m, S024 5m, S023 6m, S028 7m, S011 8m...
	desde := p.T0.Add(2 * time.Minute)
	ate := p.T0.Add(8 * time.Minute)
	w := pedidoEscalas(t, p, p.T0, url.Values{
		"desde": {desde.Format(time.RFC3339)},
		"ate":   {ate.Format(time.RFC3339)},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("estado %d", w.Code)
	}
	var resp respostaEscalas
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range resp.Servicos {
		ids = append(ids, s.ServicoID)
	}
	esperado := []string{"S020", "S021", "S024", "S023", "S028"}
	if !iguais(ids, esperado) {
		t.Fatalf("serviços = %v; esperado %v (2 min incluído, 8 min excluído)", ids, esperado)
	}
}

func TestEscalasPartidaPrevistaSemAtraso(t *testing.T) {
	p := planoSemFalhas(t)
	w := pedidoEscalas(t, p, p.T0, url.Values{"desde": {p.T0.Format(time.RFC3339)}, "ate": {p.T0.Add(time.Hour).Format(time.RFC3339)}})
	var resp respostaEscalas
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, s := range resp.Servicos {
		if s.ServicoID == "S010" {
			// S010 parte às 4 min na escala; o atraso de 10 min não aparece.
			if want := p.T0.Add(4 * time.Minute); !s.PartidaPrevista.Equal(want) {
				t.Fatalf("partida prevista de S010 = %s; esperado %s (sem atraso)", s.PartidaPrevista, want)
			}
			if s.ViaturaID != "V-S010" {
				t.Fatalf("viatura_id = %q", s.ViaturaID)
			}
			return
		}
	}
	t.Fatal("S010 não está na resposta")
}

func TestEscalasJanelaPorOmissao(t *testing.T) {
	p := planoSemFalhas(t)
	w := pedidoEscalas(t, p, p.T0, nil)
	var resp respostaEscalas
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	// Todos os serviços do demo chegam dentro de [agora-1 h, agora+24 h].
	if len(resp.Servicos) != len(p.Servicos) {
		t.Fatalf("serviços = %d; esperado %d", len(resp.Servicos), len(p.Servicos))
	}
	for i := 1; i < len(resp.Servicos); i++ {
		a, b := resp.Servicos[i-1], resp.Servicos[i]
		if b.ChegadaPrevista.Before(a.ChegadaPrevista) {
			t.Fatal("a resposta não está ordenada por chegada")
		}
	}
}

func TestEscalasParametroInvalidoDa400(t *testing.T) {
	p := planoSemFalhas(t)
	w := pedidoEscalas(t, p, p.T0, url.Values{"desde": {"ontem"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("estado %d; esperado 400", w.Code)
	}
}

func TestEstadoDevolveOsContadores(t *testing.T) {
	p := planoSemFalhas(t)
	mux := novoMuxEscalas(p, relogio.NovoFalso(p.T0), NovosContadores())
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/estado", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("estado %d", w.Code)
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	for _, chave := range []string{"enviados", "erros", "por_tipo", "falhas"} {
		if _, ok := m[chave]; !ok {
			t.Errorf("/estado sem o campo %q", chave)
		}
	}
}

func iguais(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
