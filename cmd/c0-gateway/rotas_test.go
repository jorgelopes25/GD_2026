package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// chamada regista um comando enviado pelo C0.
type chamada struct {
	comando, utilizador string
	params              map[string]any
}

// comandosFalsos regista os comandos e devolve a resposta (ou o erro) preparados.
type comandosFalsos struct {
	mu       sync.Mutex
	chamadas []chamada
	resposta mensagens.RespostaGestor
	erro     error
}

func (f *comandosFalsos) Enviar(_ context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var m map[string]any
	b, _ := json.Marshal(params)
	json.Unmarshal(b, &m)
	f.chamadas = append(f.chamadas, chamada{comando, utilizador, m})
	return f.resposta, f.erro
}

func (f *comandosFalsos) ultima(t *testing.T) chamada {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.chamadas) == 0 {
		t.Fatal("nenhum comando enviado")
	}
	return f.chamadas[len(f.chamadas)-1]
}

// projecoesFalsas devolve listas preparadas por tipo.
type projecoesFalsas map[string][]json.RawMessage

func (p projecoesFalsas) Lista(tipo string) []json.RawMessage { return p[tipo] }

func depsTeste(f *comandosFalsos, p LeitorProjecoes) *Dependencias {
	if p == nil {
		p = projecoesVazias{}
	}
	return &Dependencias{
		Comandos: f, Projecoes: p, Difusor: NovoDifusor(), Relogio: relogio.Real(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), TimeoutComando: 2 * time.Second,
	}
}

// pedir faz um pedido ao router e devolve a resposta.
func pedir(t *testing.T, h http.Handler, metodo, caminho, corpo string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if corpo == "" {
		r = httptest.NewRequest(metodo, caminho, nil)
	} else {
		r = httptest.NewRequest(metodo, caminho, strings.NewReader(corpo))
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestEstaticosESaudeComCabecalhosDeSeguranca(t *testing.T) {
	h := novoRouter(depsTeste(&comandosFalsos{}, nil))
	w := pedir(t, h, http.MethodGet, "/", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "TwinPark") {
		t.Fatalf("GET / = %d", w.Code)
	}
	if pedir(t, h, http.MethodGet, "/css/estilo.css", "").Code != http.StatusOK {
		t.Fatal("o CSS não é servido")
	}
	s := pedir(t, h, http.MethodGet, "/saude", "")
	if s.Code != http.StatusOK {
		t.Fatalf("/saude = %d", s.Code)
	}
	for cab, val := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY",
		"Content-Security-Policy": "default-src 'self'", "Referrer-Policy": "no-referrer"} {
		if got := s.Header().Get(cab); got != val {
			t.Errorf("%s = %q; esperado %q", cab, got, val)
		}
	}
}

// /metricas do C0: cada pedido conta em pedidos_http e na latência da rota que o ServeMux escolheu.
func TestMetricasHTTPPorRota(t *testing.T) {
	deps := depsTeste(&comandosFalsos{}, nil)
	deps.Metricas = metricas.Novo()
	h := novoRouter(deps)
	pedir(t, h, http.MethodGet, "/api/estado", "")
	pedir(t, h, http.MethodGet, "/api/estado", "")
	pedir(t, h, http.MethodGet, "/css/estilo.css", "")
	m := deps.Metricas.Instantaneo()
	if m["pedidos_http"] != int64(3) {
		t.Fatalf("pedidos_http = %v; esperado 3", m["pedidos_http"])
	}
	if r, ok := m["latencia_http_get_api_estado"].(map[string]any); !ok || r["n"] != 2 {
		t.Fatalf("latencia_http_get_api_estado = %v (métricas: %v)", m["latencia_http_get_api_estado"], m)
	}
	if _, ok := m["latencia_http_estaticos"]; !ok {
		t.Fatalf("sem latencia_http_estaticos: %v", m)
	}
	if m["clientes_sse"] != int64(0) {
		t.Fatalf("clientes_sse = %v; esperado 0", m["clientes_sse"])
	}
	if got := nomeRota("POST /api/alocacoes/{id}/confirmar"); got != "post_api_alocacoes_id_confirmar" {
		t.Fatalf("nomeRota = %q", got)
	}
}

func TestGravarEspacoEnviaOComandoCerto(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]any{"espaco_id": "CAIS01", "versao": 1})}
	h := novoRouter(depsTeste(f, nil))
	w := pedir(t, h, http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01","tipo":"CAIS"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("estado %d: %s", w.Code, w.Body.String())
	}
	c := f.ultima(t)
	if c.comando != "topologia.gravar_espaco" || c.utilizador != utilizadorDoDesenvolvimento {
		t.Fatalf("comando = %s por %s", c.comando, c.utilizador)
	}
	if c.params["versao_esperada"] != float64(0) {
		t.Fatalf("versao_esperada = %v; esperado 0 (criar)", c.params["versao_esperada"])
	}
	if el := c.params["elemento"].(map[string]any); el["espaco_id"] != "CAIS01" {
		t.Fatalf("elemento = %v", el)
	}
}

func TestAtualizarElementoUsaAVersaoDoCorpo(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]any{})}
	h := novoRouter(depsTeste(f, nil))
	w := pedir(t, h, http.MethodPut, "/api/topologia/fonte/SENSOR-1", `{"fonte_id":"SENSOR-1","versao":4}`)
	if w.Code != http.StatusOK {
		t.Fatalf("estado %d: %s", w.Code, w.Body.String())
	}
	if c := f.ultima(t); c.params["versao_esperada"] != float64(4) {
		t.Fatalf("versao_esperada = %v; esperado 4", c.params["versao_esperada"])
	}
	// O id do corpo tem de ser o do caminho.
	if w := pedir(t, h, http.MethodPut, "/api/topologia/fonte/SENSOR-1", `{"fonte_id":"OUTRO","versao":4}`); w.Code != http.StatusBadRequest {
		t.Fatalf("id diferente: estado %d", w.Code)
	}
	if w := pedir(t, h, http.MethodPut, "/api/topologia/fonte/SENSOR-1", `{"fonte_id":"SENSOR-1"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("sem versao: estado %d", w.Code)
	}
}

func TestRemoverElementoEnviaRemover(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]any{})}
	h := novoRouter(depsTeste(f, nil))
	if w := pedir(t, h, http.MethodDelete, "/api/topologia/fonte/SENSOR-1?versao=3", ""); w.Code != http.StatusOK {
		t.Fatalf("estado %d: %s", w.Code, w.Body.String())
	}
	c := f.ultima(t)
	if c.comando != "topologia.remover" || c.params["tipo"] != "FONTE" || c.params["id"] != "SENSOR-1" || c.params["versao_esperada"] != float64(3) {
		t.Fatalf("comando = %s %v", c.comando, c.params)
	}
	if w := pedir(t, h, http.MethodDelete, "/api/topologia/fonte/SENSOR-1", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("sem versao na query: estado %d", w.Code)
	}
}

func TestAcoesDeAlocacaoEAlertasEnviamOsComandos(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]any{})}
	h := novoRouter(depsTeste(f, nil))
	pedir(t, h, http.MethodPost, "/api/alocacoes/ATR-9/confirmar", "")
	if c := f.ultima(t); c.comando != "alocacao.confirmar_realocacao" || c.params["atribuicao_id"] != "ATR-9" {
		t.Fatalf("confirmar: %s %v", c.comando, c.params)
	}
	pedir(t, h, http.MethodPost, "/api/alocacoes/ATR-9/rejeitar", "")
	if c := f.ultima(t); c.comando != "alocacao.rejeitar_realocacao" {
		t.Fatalf("rejeitar: %s", c.comando)
	}
	pedir(t, h, http.MethodPost, "/api/alertas/AL-1/reconhecer", "")
	if c := f.ultima(t); c.comando != "alertas.reconhecer" || c.params["alerta_id"] != "AL-1" {
		t.Fatalf("reconhecer: %s %v", c.comando, c.params)
	}
}

func TestRotasDeSimulacaoEnviamOsComandos(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]any{})}
	h := novoRouter(depsTeste(f, nil))
	for _, c := range []struct {
		metodo, caminho, corpo, comando string
		estado                          int
		params                          map[string]any
	}{
		{"GET", "/api/simulacoes", "", "simulacao.listar", 200, nil},
		{"POST", "/api/simulacoes", `{"nome":"X"}`, "simulacao.criar_cenario", 201, map[string]any{"nome": "X"}},
		{"POST", "/api/simulacoes/referencias", `{"nome":"R"}`, "simulacao.criar_referencia", 201, map[string]any{"nome": "R"}},
		{"GET", "/api/simulacoes/comparacao?a=C1&b=C2", "", "simulacao.comparar", 200, map[string]any{"cenario_a": "C1", "cenario_b": "C2"}},
		{"GET", "/api/simulacoes/C1", "", "simulacao.obter", 200, map[string]any{"cenario_id": "C1"}},
		{"POST", "/api/simulacoes/C1/executar", "", "simulacao.executar", 202, map[string]any{"cenario_id": "C1"}},
	} {
		w := pedir(t, h, c.metodo, c.caminho, c.corpo)
		u := f.ultima(t)
		if w.Code != c.estado || u.comando != c.comando {
			t.Errorf("%s %s: %d %s, esperado %d %s", c.metodo, c.caminho, w.Code, u.comando, c.estado, c.comando)
		}
		for k, v := range c.params {
			if u.params[k] != v {
				t.Errorf("%s: %s = %v, esperado %v", c.comando, k, u.params[k], v)
			}
		}
	}
}

func TestCodigosDoServicoViramEstadosHTTP(t *testing.T) {
	casos := map[mensagens.CodigoResposta]int{
		mensagens.CodigoInvalido:      http.StatusBadRequest,
		mensagens.CodigoProibido:      http.StatusForbidden,
		mensagens.CodigoNaoEncontrado: http.StatusNotFound,
		mensagens.CodigoConflito:      http.StatusConflict,
		mensagens.CodigoErroInterno:   http.StatusInternalServerError,
	}
	for codigo, esperado := range casos {
		f := &comandosFalsos{resposta: gestor.Erro(codigo, "motivo")}
		w := pedir(t, novoRouter(depsTeste(f, nil)), http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"X"}`)
		if w.Code != esperado {
			t.Errorf("%s: estado %d; esperado %d", codigo, w.Code, esperado)
		}
		var e corpoErro
		json.Unmarshal(w.Body.Bytes(), &e)
		if e.Erro.Codigo != string(codigo) || e.Erro.Mensagem != "motivo" {
			t.Errorf("%s: corpo de erro = %+v", codigo, e)
		}
	}
}

func TestSemRespostaADTempoDa504(t *testing.T) {
	f := &comandosFalsos{erro: context.DeadlineExceeded}
	w := pedir(t, novoRouter(depsTeste(f, nil)), http.MethodGet, "/api/regras", "")
	if w.Code != http.StatusGatewayTimeout || !strings.Contains(w.Body.String(), codigoTimeout) {
		t.Fatalf("estado %d: %s", w.Code, w.Body.String())
	}
}

func TestErroDeEnvioDa500(t *testing.T) {
	f := &comandosFalsos{erro: errors.New("kafka caiu")}
	if w := pedir(t, novoRouter(depsTeste(f, nil)), http.MethodGet, "/api/regras", ""); w.Code != http.StatusInternalServerError {
		t.Fatalf("estado %d", w.Code)
	}
}

func TestCorpoInvalidoEAcimaDoLimite(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(nil)}
	h := novoRouter(depsTeste(f, nil))
	if w := pedir(t, h, http.MethodPost, "/api/regras", "{nao json"); w.Code != http.StatusBadRequest {
		t.Fatalf("JSON inválido: estado %d", w.Code)
	}
	grande := bytes.Repeat([]byte("a"), limiteCorpo+10)
	grande = append([]byte(`{"x":"`), append(grande, []byte(`"}`)...)...)
	if w := pedir(t, h, http.MethodPost, "/api/regras", string(grande)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("corpo acima do limite: estado %d", w.Code)
	}
}

func TestProjecoesFiltramPorEstadoECondutor(t *testing.T) {
	proj := projecoesFalsas{
		"ATRIBUICAO": {
			json.RawMessage(`{"atribuicao_id":"A1","servico_id":"S010","estado":"ATIVA"}`),
			json.RawMessage(`{"atribuicao_id":"A2","servico_id":"S011","estado":"PROPOSTA"}`),
		},
		"ALERTA": {json.RawMessage(`{"alerta_id":"L1","estado":"ATIVO"}`)},
	}
	h := novoRouter(depsTeste(&comandosFalsos{}, proj))

	w := pedir(t, h, http.MethodGet, "/api/alocacoes?estado=PROPOSTA", "")
	if !strings.Contains(w.Body.String(), `"A2"`) || strings.Contains(w.Body.String(), `"A1"`) {
		t.Fatalf("filtro de alocações: %s", w.Body.String())
	}
	if w := pedir(t, h, http.MethodGet, "/api/alertas?estado=ATIVO", ""); !strings.Contains(w.Body.String(), `"L1"`) {
		t.Fatalf("alertas: %s", w.Body.String())
	}
	if w := pedir(t, h, http.MethodGet, "/api/condutor/S010", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"A1"`) {
		t.Fatalf("condutor S010: %d %s", w.Code, w.Body.String())
	}
	if w := pedir(t, h, http.MethodGet, "/api/condutor/S999", ""); w.Code != http.StatusNotFound {
		t.Fatalf("condutor sem atribuição: %d", w.Code)
	}
	if w := pedir(t, h, http.MethodGet, "/api/previsoes", ""); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("lista vazia devia ser []: %s", w.Body.String())
	}
}

// Depois de uma realocação confirmada, o condutor segue a nova (ATIVA) e não a original (REALOCADA), mesmo que a
// original venha primeiro na ordem das chaves; uma proposta por decidir nunca aparece ao condutor.
func TestCondutorSegueAAtribuicaoEmVigor(t *testing.T) {
	proj := projecoesFalsas{
		"ATRIBUICAO": {
			json.RawMessage(`{"atribuicao_id":"A1","servico_id":"S011","espaco_id":"CAIS03","estado":"REALOCADA","inicio_previsto":"2026-12-28T10:42:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A2","servico_id":"S011","espaco_id":"CAIS04","estado":"ATIVA","inicio_previsto":"2026-12-28T10:42:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A3","servico_id":"S012","espaco_id":"CAIS05","estado":"ATIVA","inicio_previsto":"2026-12-28T11:00:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A4","servico_id":"S012","espaco_id":"CAIS06","estado":"PROPOSTA","inicio_previsto":"2026-12-28T11:00:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A5","servico_id":"S013","espaco_id":"CAIS07","estado":"PROPOSTA","inicio_previsto":"2026-12-28T11:00:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A6","servico_id":"S014","espaco_id":"CAIS08","estado":"ATIVA","inicio_previsto":"2026-12-28T12:00:00Z"}`),
			json.RawMessage(`{"atribuicao_id":"A7","servico_id":"S014","espaco_id":"CAIS09","estado":"EM_CURSO","inicio_previsto":"2026-12-28T09:00:00Z"}`),
		},
	}
	h := novoRouter(depsTeste(&comandosFalsos{}, proj))
	for servico, esperado := range map[string]string{"S011": `"CAIS04"`, "S012": `"CAIS05"`, "S014": `"CAIS09"`} {
		w := pedir(t, h, http.MethodGet, "/api/condutor/"+servico, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), esperado) {
			t.Errorf("condutor %s: %d %s (esperava %s)", servico, w.Code, w.Body.String(), esperado)
		}
	}
	if w := pedir(t, h, http.MethodGet, "/api/condutor/S013", ""); w.Code != http.StatusNotFound {
		t.Errorf("só com proposta devia ser 404: %d %s", w.Code, w.Body.String())
	}
}

func TestAnomaliasEnviamOsFiltrosDaQuery(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok([]any{})}
	h := novoRouter(depsTeste(f, nil))
	pedir(t, h, http.MethodGet, "/api/anomalias?fonte=SENSOR-1&motivo=SENSOR_DESCONHECIDO&desde=2026-12-28T10:00:00Z&limite=20", "")
	c := f.ultima(t)
	if c.comando != "indicadores.listar_anomalias" || c.params["fonte_id"] != "SENSOR-1" || c.params["motivo"] != "SENSOR_DESCONHECIDO" ||
		c.params["desde"] != "2026-12-28T10:00:00Z" || c.params["limite"] != float64(20) {
		t.Fatalf("anomalias: %s %v", c.comando, c.params)
	}
	if _, existe := c.params["ate"]; existe {
		t.Fatalf("filtro ausente não devia ser enviado: %v", c.params)
	}

	pedir(t, h, http.MethodGet, "/api/anomalias", "")
	if c := f.ultima(t); len(c.params) != 0 {
		t.Fatalf("sem filtros devia enviar {}: %v", c.params)
	}
}

func TestAnomaliasRecusamFiltrosMalEscritos(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok([]any{})}
	h := novoRouter(depsTeste(f, nil))
	for _, q := range []string{"desde=ontem", "ate=2026-12-28", "limite=0", "limite=501", "limite=dez"} {
		if w := pedir(t, h, http.MethodGet, "/api/anomalias?"+q, ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", q, w.Code, w.Body.String())
		}
	}
}

func TestStreamEntregaEventosPublicados(t *testing.T) {
	d := depsTeste(&comandosFalsos{}, nil)
	srv := httptest.NewServer(novoRouter(d))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	// Espera que a subscrição esteja registada antes de publicar.
	for d.Difusor.Subscritores() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	d.Difusor.Publicar("estado_espaco", map[string]string{"espaco_id": "CAIS01"})

	leitor := bufio.NewReader(resp.Body)
	var tipo, dados string
	for i := 0; i < 10 && dados == ""; i++ {
		linha, err := leitor.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasPrefix(linha, "event: "):
			tipo = strings.TrimSpace(strings.TrimPrefix(linha, "event: "))
		case strings.HasPrefix(linha, "data: "):
			dados = strings.TrimSpace(strings.TrimPrefix(linha, "data: "))
		}
	}
	if tipo != "estado_espaco" || !strings.Contains(dados, "CAIS01") {
		t.Fatalf("evento = %q %q", tipo, dados)
	}
}

func TestDifusorDesligaClienteLento(t *testing.T) {
	d := NovoDifusor()
	ch, _ := d.Subscrever()
	for i := 0; i < capacidadeSubscritor+1; i++ {
		d.Publicar("x", i) // ninguém lê: o canal enche e o cliente é desligado
	}
	if d.Subscritores() != 0 {
		t.Fatal("um cliente que não lê devia ser desligado")
	}
	// O canal fechado acaba o ciclo de leitura de quem o tem.
	for range ch {
	}
}
