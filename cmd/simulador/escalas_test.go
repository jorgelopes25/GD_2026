package main

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// servidorDeTeste monta o servidor de escalas com um relógio falso que começa em agora; a simulação arranca em T0.
func servidorDeTeste(p *Plano, agora time.Time, velocidade float64, indisponivel []dadosref.Intervalo) *http.ServeMux {
	rel := relogio.NovoFalso(agora)
	return novoMuxEscalas(novoServidorEscalas(p, rel, p.T0, velocidade, indisponivel, NovosContadores()))
}

// pedido faz um pedido ao mux e devolve a resposta.
func pedido(mux *http.ServeMux, metodo, alvo string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(metodo, alvo, nil))
	return w
}

// consulta monta o caminho com parâmetros de desde e ate em RFC 3339.
func consulta(caminho string, desde, ate time.Time) string {
	q := url.Values{"desde": {desde.Format(time.RFC3339)}, "ate": {ate.Format(time.RFC3339)}}
	return caminho + "?" + q.Encode()
}

func decodificarEscalas(t *testing.T, w *httptest.ResponseRecorder) respostaEscalas {
	t.Helper()
	var resp respostaEscalas
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("corpo não é JSON de escalas: %v", err)
	}
	return resp
}

func TestEscalasFiltroDesdeInclusivoAteExclusivo(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	// Chegadas do demo: S010 1m, S020 2m, S021 3m, S024 5m, S023 6m, S028 7m, S011 8m...
	w := pedido(mux, http.MethodGet, consulta("/escalas", p.T0.Add(2*time.Minute), p.T0.Add(8*time.Minute)))
	if w.Code != http.StatusOK {
		t.Fatalf("estado %d", w.Code)
	}
	var ids []string
	for _, s := range decodificarEscalas(t, w).Servicos {
		ids = append(ids, s.ServicoID)
	}
	esperado := []string{"S020", "S021", "S024", "S023", "S028"}
	if !iguais(ids, esperado) {
		t.Fatalf("serviços = %v; esperado %v (2 min incluído, 8 min excluído)", ids, esperado)
	}
}

func TestEscalasPartidaPrevistaSemAtraso(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	resp := decodificarEscalas(t, pedido(mux, http.MethodGet, consulta("/escalas", p.T0, p.T0.Add(time.Hour))))
	for _, s := range resp.Servicos {
		if s.ServicoID == "S010" {
			// S010 parte às 4 min na escala; o atraso de 10 min não aparece.
			if want := formatarInstante(p.T0.Add(4 * time.Minute)); s.PartidaPrevista != want {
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

func TestEscalasChegadaEscalaPelaVelocidade(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 60, nil)
	resp := decodificarEscalas(t, pedido(mux, http.MethodGet, consulta("/escalas", p.T0, p.T0.Add(time.Hour))))
	for _, s := range resp.Servicos {
		if s.ServicoID == "S010" {
			// Chegada às 1 min simuladas: com velocidade 60 corresponde a 1 s real depois de T0.
			if want := formatarInstante(p.T0.Add(time.Second)); s.ChegadaPrevista != want {
				t.Fatalf("chegada prevista = %s; esperado %s", s.ChegadaPrevista, want)
			}
			return
		}
	}
	t.Fatal("S010 não está na resposta")
}

func TestEscalasJanelaPorOmissao(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	resp := decodificarEscalas(t, pedido(mux, http.MethodGet, "/escalas"))
	// Todos os serviços do demo chegam dentro de [agora-1 h, agora+24 h].
	if len(resp.Servicos) != len(p.Servicos) {
		t.Fatalf("serviços = %d; esperado %d", len(resp.Servicos), len(p.Servicos))
	}
	for i := 1; i < len(resp.Servicos); i++ {
		if resp.Servicos[i].ChegadaPrevista < resp.Servicos[i-1].ChegadaPrevista {
			t.Fatal("a resposta não está ordenada por chegada")
		}
	}
}

func TestEscalasParametroInvalidoDa400(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	if w := pedido(mux, http.MethodGet, "/escalas?desde=ontem"); w.Code != http.StatusBadRequest {
		t.Fatalf("estado %d; esperado 400", w.Code)
	}
}

func TestIndisponibilidadeDoCenarioDaUm503(t *testing.T) {
	p := planoSemFalhas(t)
	intervalos := []dadosref.Intervalo{{Desde: dadosref.Duracao(5 * time.Minute), Ate: dadosref.Duracao(7 * time.Minute)}}
	cases := []struct {
		nome   string
		offset time.Duration
		want   int
	}{
		{"antes do intervalo", 4 * time.Minute, http.StatusOK},
		{"no início (inclusivo)", 5 * time.Minute, http.StatusServiceUnavailable},
		{"a meio", 6 * time.Minute, http.StatusServiceUnavailable},
		{"no fim (exclusivo)", 7 * time.Minute, http.StatusOK},
	}
	for _, c := range cases {
		mux := servidorDeTeste(p, p.T0.Add(c.offset), 1, intervalos)
		for _, alvo := range []string{"/escalas", "/escalas.csv"} {
			if w := pedido(mux, http.MethodGet, alvo); w.Code != c.want {
				t.Errorf("%s, %s: estado %d; esperado %d", c.nome, alvo, w.Code, c.want)
			}
		}
	}
}

func TestControloManualForcaAIndisponibilidade(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	if w := pedido(mux, http.MethodPost, "/controlo/escalas?disponivel=false"); w.Code != http.StatusOK {
		t.Fatalf("POST estado %d", w.Code)
	}
	if w := pedido(mux, http.MethodGet, "/escalas"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("depois de disponivel=false, estado %d; esperado 503", w.Code)
	}
	if w := pedido(mux, http.MethodPost, "/controlo/escalas?disponivel=true"); w.Code != http.StatusOK {
		t.Fatalf("POST estado %d", w.Code)
	}
	if w := pedido(mux, http.MethodGet, "/escalas"); w.Code != http.StatusOK {
		t.Fatalf("depois de disponivel=true, estado %d; esperado 200", w.Code)
	}
	if w := pedido(mux, http.MethodPost, "/controlo/escalas?disponivel=talvez"); w.Code != http.StatusBadRequest {
		t.Fatalf("valor inválido: estado %d; esperado 400", w.Code)
	}
}

func TestControloManualSobrepoeSeNaJanelaDeFalha(t *testing.T) {
	p := planoSemFalhas(t)
	intervalos := []dadosref.Intervalo{{Desde: dadosref.Duracao(5 * time.Minute), Ate: dadosref.Duracao(7 * time.Minute)}}
	mux := servidorDeTeste(p, p.T0.Add(6*time.Minute), 1, intervalos)
	pedido(mux, http.MethodPost, "/controlo/escalas?disponivel=true")
	if w := pedido(mux, http.MethodGet, "/escalas"); w.Code != http.StatusOK {
		t.Fatalf("forçado disponível dentro da janela: estado %d; esperado 200", w.Code)
	}
}

func TestCSVTemAsMesmasColunasEOsMesmosServicos(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	w := pedido(mux, http.MethodGet, consulta("/escalas.csv", p.T0, p.T0.Add(time.Hour)))
	if w.Code != http.StatusOK {
		t.Fatalf("estado %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("Content-Type = %q", ct)
	}
	linhas, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(linhas[0], ",") != strings.Join(cabecalhoCSV, ",") {
		t.Fatalf("cabeçalho = %v", linhas[0])
	}
	if len(linhas)-1 != len(p.Servicos) {
		t.Fatalf("linhas de dados = %d; esperado %d", len(linhas)-1, len(p.Servicos))
	}
	if linhas[1][0] != "S010" || linhas[1][1] != "V-S010" || linhas[1][4] != "CAIS03" {
		t.Fatalf("primeira linha = %v", linhas[1])
	}
}

func TestEstadoDevolveOsContadores(t *testing.T) {
	p := planoSemFalhas(t)
	mux := servidorDeTeste(p, p.T0, 1, nil)
	w := pedido(mux, http.MethodGet, "/estado")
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
