package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// produtorEscalasFalso regista as publicações de escalas e anomalias.
type produtorEscalasFalso struct {
	mu        sync.Mutex
	escalas   []publicacaoEscala
	anomalias []publicacaoAnomalia
}

type publicacaoEscala struct {
	chave  string
	escala *mensagens.Escala
}

type publicacaoAnomalia struct {
	chave string
	anom  *mensagens.Anomalia
}

func (p *produtorEscalasFalso) Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	switch topico {
	case mensagens.TopicoEscalas:
		if escala, ok := payload.(*mensagens.Escala); ok {
			p.escalas = append(p.escalas, publicacaoEscala{chave, escala})
		}
	case mensagens.TopicoAnomalias:
		if anom, ok := payload.(*mensagens.Anomalia); ok {
			p.anomalias = append(p.anomalias, publicacaoAnomalia{chave, anom})
		}
	}
	return mensagens.Envelope{}, nil
}

func (p *produtorEscalasFalso) listaEscalas() []publicacaoEscala {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]publicacaoEscala(nil), p.escalas...)
}

func (p *produtorEscalasFalso) listaAnomalias() []publicacaoAnomalia {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]publicacaoAnomalia(nil), p.anomalias...)
}

func (p *produtorEscalasFalso) resetar() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.escalas = nil
	p.anomalias = nil
}

// criarServico cria um serviço para o teste.
func criarServico(id, tipo string, chegada, partida time.Time) map[string]interface{} {
	return map[string]interface{}{
		"servico_id":       id,
		"tipo_viatura":     tipo,
		"comprimento_m":    15.0,
		"chegada_prevista": chegada.Format(time.RFC3339),
		"partida_prevista": partida.Format(time.RFC3339),
	}
}

func TestEscalasPublicaTudoNaPrimeiraConsulta(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	t0 := time.Unix(0, 0)
	servicos := []map[string]interface{}{
		criarServico("SVC001", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour)),
		criarServico("SVC002", "URBANO", t0.Add(3*time.Hour), t0.Add(4*time.Hour)),
	}

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(respostaEscalas(servicos))
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)
	cons.consultar(context.Background())

	escalas := prod.listaEscalas()
	if len(escalas) != 2 {
		t.Fatalf("esperava 2 escalas na primeira consulta, obtive %d", len(escalas))
	}
	if escalas[0].escala.ServicoID != "SVC001" || escalas[1].escala.ServicoID != "SVC002" {
		t.Fatalf("escalas com IDs errados")
	}
}

func TestEscalasSemAlteracoesNaoPublica(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	t0 := time.Unix(0, 0)
	// Com os campos opcionais preenchidos: o hash tem de usar os valores, não os endereços dos ponteiros.
	comOpcionais := criarServico("SVC002", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour))
	comOpcionais["viatura_id"] = "V-SVC002"
	comOpcionais["espaco_preferido"] = "CAIS03"
	servicos := []map[string]interface{}{
		criarServico("SVC001", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour)),
		comOpcionais,
	}

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(respostaEscalas(servicos))
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)

	// Primeira consulta.
	cons.consultar(context.Background())
	if len(prod.listaEscalas()) != 2 {
		t.Fatal("primeira consulta deveria publicar 2 escalas")
	}

	// Segunda consulta (sem alterações).
	prod.resetar()
	cons.consultar(context.Background())
	if len(prod.listaEscalas()) != 0 {
		t.Fatalf("segunda consulta sem alterações deveria não publicar nada, publicou %d", len(prod.listaEscalas()))
	}
}

func TestEscalasAlteracaoPublicaApenasAlterado(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	t0 := time.Unix(0, 0)
	servicos1 := []map[string]interface{}{
		criarServico("SVC001", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour)),
		criarServico("SVC002", "URBANO", t0.Add(3*time.Hour), t0.Add(4*time.Hour)),
	}

	contador := 0
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contador == 0 {
			json.NewEncoder(w).Encode(respostaEscalas(servicos1))
		} else {
			// Segunda consulta: alterar SVC002.
			servicos2 := []map[string]interface{}{
				criarServico("SVC001", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour)),
				criarServico("SVC002", "URBANO", t0.Add(3*time.Hour), t0.Add(5*time.Hour)), // partida alterada
			}
			json.NewEncoder(w).Encode(respostaEscalas(servicos2))
		}
		contador++
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)

	// Primeira consulta.
	cons.consultar(context.Background())
	if len(prod.listaEscalas()) != 2 {
		t.Fatal("primeira consulta deveria publicar 2 escalas")
	}

	// Segunda consulta (com alteração).
	prod.resetar()
	cons.consultar(context.Background())
	escalas := prod.listaEscalas()
	if len(escalas) != 1 {
		t.Fatalf("segunda consulta com alteração deveria publicar 1 escala, publicou %d", len(escalas))
	}
	if escalas[0].escala.ServicoID != "SVC002" {
		t.Fatalf("deveria publicar SVC002 alterada, publicou %s", escalas[0].escala.ServicoID)
	}
}

func TestEscalas503PublicaAnomaliaUmaVez(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	contador := 0
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contador < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(respostaEscalas([]map[string]interface{}{}))
		}
		contador++
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)

	// Primeira falha.
	cons.consultar(context.Background())
	anomalias := prod.listaAnomalias()
	if len(anomalias) != 1 {
		t.Fatalf("primeira falha deveria publicar 1 anomalia, publicou %d", len(anomalias))
	}
	if anomalias[0].anom.Motivo != mensagens.MotivoFonteIndisponivel {
		t.Fatalf("anomalia deveria ser FONTE_INDISPONIVEL, obtive %v", anomalias[0].anom.Motivo)
	}

	// Segunda falha (não publica anomalia).
	prod.resetar()
	cons.consultar(context.Background())
	if len(prod.listaAnomalias()) != 0 {
		t.Fatalf("segunda falha não deveria publicar anomalia, publicou %d", len(prod.listaAnomalias()))
	}

	// Terceira falha (continua sem publicar).
	prod.resetar()
	cons.consultar(context.Background())
	if len(prod.listaAnomalias()) != 0 {
		t.Fatalf("terceira falha não deveria publicar anomalia, publicou %d", len(prod.listaAnomalias()))
	}

	// Recuperação (republica tudo).
	prod.resetar()
	cons.consultar(context.Background())
	// Nesta consulta não há escalas, portanto não há nada a republicar.
	if len(prod.listaAnomalias()) != 0 {
		t.Fatalf("após recuperação sem escalas não deveria publicar anomalia, publicou %d", len(prod.listaAnomalias()))
	}
}

func TestEscalasRecuperacaoRepublicaTudo(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	t0 := time.Unix(0, 0)
	servicos := []map[string]interface{}{
		criarServico("SVC001", "URBANO", t0.Add(1*time.Hour), t0.Add(2*time.Hour)),
	}

	contador := 0
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contador == 0 {
			// Primeira consulta: sucesso.
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(respostaEscalas(servicos))
		} else if contador < 3 {
			// Falhas.
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			// Recuperação.
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(respostaEscalas(servicos))
		}
		contador++
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)

	// Primeira consulta: publica 1.
	cons.consultar(context.Background())
	if len(prod.listaEscalas()) != 1 {
		t.Fatalf("primeira consulta deveria publicar 1 escala, publicou %d", len(prod.listaEscalas()))
	}

	// Falhas.
	prod.resetar()
	cons.consultar(context.Background())
	cons.consultar(context.Background())

	// Recuperação: republica 1.
	prod.resetar()
	cons.consultar(context.Background())
	escalas := prod.listaEscalas()
	if len(escalas) != 1 {
		t.Fatalf("após recuperação deveria publicar 1 escala, publicou %d", len(escalas))
	}
	if escalas[0].escala.ServicoID != "SVC001" {
		t.Fatalf("deveria publicar SVC001, publicou %s", escalas[0].escala.ServicoID)
	}
}

func TestEscalasInvalidaPublicaAnomalia(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(time.Unix(0, 0))
	prod := &produtorEscalasFalso{}

	servicos := []map[string]interface{}{
		{
			"servico_id": "SVC001",
			"viatura_id": "V-SVC001",
			// tipo_viatura em falta → inválido
			"comprimento_m":    15.0,
			"chegada_prevista": time.Unix(1, 0).Format(time.RFC3339),
			"partida_prevista": time.Unix(2, 0).Format(time.RFC3339),
		},
	}

	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(respostaEscalas(servicos))
	}))
	defer servidor.Close()

	cons := NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, rel, prod, segredoTeste, reg, log)
	cons.consultar(context.Background())

	anomalias := prod.listaAnomalias()
	if len(anomalias) != 1 {
		t.Fatalf("serviço inválido deveria publicar 1 anomalia, publicou %d", len(anomalias))
	}
	if anomalias[0].anom.Motivo != mensagens.MotivoValorInvalido {
		t.Fatalf("anomalia deveria ser VALOR_INVALIDO, obtive %v", anomalias[0].anom.Motivo)
	}

	// O contrato recusa um payload que não seja JSON, e a viatura não sai do C1 em claro.
	anom := anomalias[0].anom
	if err := anom.Validar(); err != nil {
		t.Errorf("a anomalia não cumpre o contrato: %v", err)
	}
	if _, err := json.Marshal(anom); err != nil {
		t.Errorf("a anomalia não serializa, logo não se publica: %v", err)
	}
	if p := string(anom.PayloadOriginal); !strings.Contains(p, `"servico_id":"SVC001"`) || strings.Contains(p, "V-SVC001") {
		t.Errorf("payload original = %s", p)
	}

	escalas := prod.listaEscalas()
	if len(escalas) != 0 {
		t.Fatalf("serviço inválido não deveria publicar escala, publicou %d", len(escalas))
	}
}

// respostaEscalas embrulha os serviços no corpo do contrato de GET /escalas.
func respostaEscalas(servicos []map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"gerado_em": "2026-12-18T08:00:00.000Z", "servicos": servicos}
}

func TestLerRespostaEscalasSegueOContrato(t *testing.T) {
	s, err := lerRespostaEscalas([]byte(`{"gerado_em":"2026-12-18T08:00:00.000Z","servicos":[{"servico_id":"S1"}]}`))
	if err != nil || len(s) != 1 || s[0]["servico_id"] != "S1" {
		t.Fatalf("%v %v", s, err)
	}
	if s, err := lerRespostaEscalas([]byte(`{"gerado_em":"2026-12-18T08:00:00.000Z","servicos":[]}`)); err != nil || len(s) != 0 {
		t.Fatalf("lista vazia: %v %v", s, err)
	}
	for _, mau := range []string{`[{"servico_id":"S1"}]`, `{"gerado_em":"x"}`, `{`, `null`} {
		if _, err := lerRespostaEscalas([]byte(mau)); err == nil {
			t.Errorf("%s devia ser recusado", mau)
		}
	}
}
