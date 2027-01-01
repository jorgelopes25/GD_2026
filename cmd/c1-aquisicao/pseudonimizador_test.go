package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var segredoTeste = []byte("um-segredo-de-teste-com-32-caracteres!")

// Nenhum caminho de saída do C1 leva o viatura_id em claro: nem o evento publicado, nem as anomalias dos vários
// pontos da cadeia (antes e depois do pseudonimizador).
func TestNadaSaiDoC1ComViaturaEmClaro(t *testing.T) {
	prod := &produtorFalso{}
	entrada := make(chan Item, 100)
	reg, log := metricas.Novo(), slog.New(slog.NewTextHandler(io.Discard, nil))
	rel := relogio.Real()
	rec := novaRececao(entrada, 8192, rel, reg, log)
	cad := novaCadeia(entrada, 100, log, novoPublicador(prod, reg, log),
		&Validador{Inventario: inventarioDeTeste(t), Config: ConfigValidacao{ToleranciaFuturo: 2 * time.Second, IdadeMaxima: 24 * time.Hour, Rel: rel}, Reg: reg},
		&Pseudonimizador{Segredo: segredoTeste},
		NovoDeduplicador(10*time.Minute, 1000, rel, reg, log),
		NovoOrdenador(2*time.Second, rel, log),
	)
	feita := cad.Executar(context.Background())

	comViatura := strings.Replace(eventoAgora(), `"viatura_id":null`, `"viatura_id":"V-0042"`, 1)
	pedidoPost(rec, comViatura)
	pedidoPost(rec, comViatura)                                                  // DUPLICADO (depois do filtro)
	pedidoPost(rec, strings.Replace(comViatura, "SENSOR-CAIS01", "SENSOR-X", 1)) // SENSOR_DESCONHECIDO (antes)
	pedidoPost(rec, `{"evento_id":"E9","viatura_id":"V-0042","tipo_ev`)          // JSON_INVALIDO
	rec.Fechar()
	select {
	case <-feita:
	case <-time.After(10 * time.Second):
		t.Fatal("a cadeia não terminou")
	}

	eventos, motivos := 0, map[mensagens.MotivoAnomalia]bool{}
	for _, p := range prod.lista() {
		b, err := json.Marshal(p.payload)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "V-0042") {
			t.Errorf("%s publicado com a viatura em claro: %s", p.topico, b)
		}
		switch v := p.payload.(type) {
		case *mensagens.EventoValidado:
			eventos++
			if v.ViaturaID == nil || *v.ViaturaID != privacidade.Pseudonimo(segredoTeste, "V-0042") {
				t.Errorf("viatura_id do evento = %v; esperado o pseudónimo", v.ViaturaID)
			}
		case mensagens.Anomalia:
			motivos[v.Motivo] = true
		}
	}
	if eventos != 1 || !motivos[mensagens.MotivoDuplicado] || !motivos[mensagens.MotivoSensorDesconhecido] || !motivos[mensagens.MotivoJSONInvalido] {
		t.Fatalf("eventos=%d motivos=%v; esperado 1 evento e as três anomalias", eventos, motivos)
	}
}

func TestEscalasPublicamOPseudonimo(t *testing.T) {
	t0 := time.Unix(0, 0)
	com := criarServico("SVC001", "URBANO", t0.Add(time.Hour), t0.Add(2*time.Hour))
	com["viatura_id"] = "V-0042"
	sem := criarServico("SVC002", "URBANO", t0.Add(time.Hour), t0.Add(2*time.Hour))
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(respostaEscalas([]map[string]interface{}{com, sem}))
	}))
	defer servidor.Close()

	prod := &produtorEscalasFalso{}
	NovoConsultorEscalas(servidor.URL, 10*time.Second, 24*time.Hour, 5*time.Second, relogio.NovoFalso(t0), prod,
		segredoTeste, metricas.Novo(), slog.New(slog.NewTextHandler(io.Discard, nil))).consultar(context.Background())

	l := prod.listaEscalas()
	if len(l) != 2 {
		t.Fatalf("%d escalas; esperadas 2", len(l))
	}
	if v := l[0].escala.ViaturaID; v == nil || *v != privacidade.Pseudonimo(segredoTeste, "V-0042") {
		t.Errorf("viatura_id da escala = %v; esperado o pseudónimo", v)
	}
	if l[1].escala.ViaturaID != nil {
		t.Errorf("sem viatura, o campo devia ficar nulo: %v", *l[1].escala.ViaturaID)
	}
}
