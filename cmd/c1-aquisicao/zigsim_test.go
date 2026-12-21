package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const exemploZig = "testdata/zigsim_exemplo.json"

// agoraZig é o instante de receção dos testes do ZIG SIM.
var agoraZig = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

// poligonoDeTeste é o retângulo de exemplo de dados/geofence.json, com uma aresta a passar por 41.45.
var poligonoDeTeste = Poligono{{41.44, -8.36}, {41.46, -8.36}, {41.46, -8.33}, {41.44, -8.33}}

func TestZigParserLeOFormatoReal(t *testing.T) {
	// Datagrama com a estrutura exata da app (coordenadas e nome do telemóvel fictícios).
	bruto, err := os.ReadFile(exemploZig)
	if err != nil {
		t.Fatal(err)
	}
	p, err := lerZigSIM(bruto)
	if err != nil {
		t.Fatal(err)
	}
	if p.UUID != "1234" || p.Latitude != 41.45 || p.Longitude != -8.345 {
		t.Fatalf("posição = %+v", p)
	}
	if want := time.Date(2026, 12, 21, 16, 48, 54, 866_000_000, time.UTC); p.Instante == nil || !p.Instante.Equal(want) {
		t.Fatalf("instante = %v; esperado %v", p.Instante, want)
	}
}

func TestZigTimestampDeVeraoConverteParaUTC(t *testing.T) {
	// Em julho, Lisboa está em UTC+1. Sem a conversão, o C1 recusaria tudo como TIMESTAMP_FUTURO.
	got := instanteDoZig(json.RawMessage(`"2026/07/01 17:00:00.000"`))
	if want := time.Date(2026, 7, 1, 16, 0, 0, 0, time.UTC); got == nil || !got.Equal(want) {
		t.Fatalf("instante = %v; esperado %v", got, want)
	}
}

func TestZigCabecalhoEIgnoradoSemAnomalia(t *testing.T) {
	z, _, _ := zigDeTeste(t, "1234")
	bruto, err := os.ReadFile("testdata/zigsim_cabecalho.json")
	if err != nil {
		t.Fatal(err)
	}
	if itens, an := z.processar(bruto, agoraZig); len(itens) != 0 || an != nil {
		t.Fatalf("cabeçalho: itens %v, anomalia %+v; esperado nada", itens, an)
	}
}

func TestZigParserCamposOpcionaisFormatoDocumentado(t *testing.T) {
	bruto := []byte(`{"device":{"uuid":"UUID-1","name":"t","os":"ios"},"timestamp":"2026-12-18T09:59:00.500Z","sensordata":{"gps":{"latitude":41.45,"longitude":-8.34}}}`)
	p, err := lerZigSIM(bruto)
	if err != nil {
		t.Fatal(err)
	}
	if p.UUID != "UUID-1" || p.Instante == nil || !p.Instante.Equal(time.Date(2026, 12, 18, 9, 59, 0, 500_000_000, time.UTC)) {
		t.Fatalf("parser = %+v", p)
	}
	// Timestamp numérico em milissegundos também se aceita.
	p, _ = lerZigSIM([]byte(`{"uuid":"U2","timestamp":1766052000000,"gps":{"latitude":1,"longitude":2}}`))
	if p.UUID != "U2" || p.Instante == nil {
		t.Fatalf("timestamp numérico: %+v", p)
	}
	// Timestamp ilegível: o parser devolve nil e o chamador usa recebido_em.
	p, err = lerZigSIM([]byte(`{"uuid":"U3","timestamp":"ontem","gps":{"latitude":1,"longitude":2}}`))
	if err != nil || p.Instante != nil {
		t.Fatalf("timestamp ilegível: %+v %v", p, err)
	}
}

func TestZigParserRejeitaSemGpsOuJSON(t *testing.T) {
	if _, err := lerZigSIM([]byte(`{"uuid":"X"}`)); err == nil {
		t.Fatal("sem gps devia falhar")
	}
	if _, err := lerZigSIM([]byte(`{nao json`)); err == nil {
		t.Fatal("JSON inválido devia falhar")
	}
}

func TestGeofencePontosDentroForaEFronteira(t *testing.T) {
	casos := []struct {
		nome     string
		lat, lon float64
		dentro   bool
	}{
		{"centro", 41.45, -8.345, true},
		{"fora a norte", 41.50, -8.345, false},
		{"fora a oeste", 41.45, -8.40, false},
		{"fronteira a sul", 41.44, -8.345, true},
		{"canto", 41.46, -8.33, true},
		{"logo fora da fronteira leste", 41.45, -8.3299, false},
		{"exemplo de testdata", 41.45, -8.345, true},
	}
	for _, c := range casos {
		if got := poligonoDeTeste.Contem(c.lat, c.lon); got != c.dentro {
			t.Errorf("%s: Contem = %v; esperado %v", c.nome, got, c.dentro)
		}
	}
}

func TestHisteresePedeTresPosicoesSeguidas(t *testing.T) {
	// dentro, fora, dentro, fora, fora, fora → um só SAIDA (o primeiro "fora" isolado não conta).
	h := &Histerese{}
	var eventos []mensagens.TipoEvento
	for _, dentro := range []bool{true, false, true, false, false, false} {
		if e := h.Observar(dentro); e != "" {
			eventos = append(eventos, e)
		}
	}
	if len(eventos) != 1 || eventos[0] != mensagens.EventoSaida {
		t.Fatalf("eventos = %v; esperado um só SAIDA", eventos)
	}
}

func TestHistereseEntradaDepoisDeSair(t *testing.T) {
	h := &Histerese{}
	h.Observar(false) // fixa a zona: fora, sem evento
	var eventos []mensagens.TipoEvento
	for i := 0; i < 3; i++ {
		if e := h.Observar(true); e != "" {
			eventos = append(eventos, e)
		}
	}
	if len(eventos) != 1 || eventos[0] != mensagens.EventoEntrada {
		t.Fatalf("eventos = %v; esperado uma ENTRADA após três posições dentro", eventos)
	}
}

// zigDeTeste monta o receptor com um inventário que tem o telemóvel registado com o uuid dado.
func zigDeTeste(t *testing.T, uuid string) (*zigSIM, chan mensagens.Anomalia, chan Item) {
	t.Helper()
	inv := inventarioDeTeste(t)
	ext := uuid
	aplicar(t, inv, elementoFonte("GPS-01", 1, mensagens.Fonte{FonteID: "GPS-01", TipoFonte: mensagens.FonteGPS,
		EspacoID: "ACESSO-N", Ativa: true, IdentificadorExterno: &ext}))
	anomalias := make(chan mensagens.Anomalia, 10)
	entrada := make(chan Item, 10)
	rec := novaRececao(entrada, 8192, relogio.Real(), newRegistoTeste(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	z := novoZigSIM(nil, rec, inv, poligonoDeTeste, anomalias, 8192)
	return z, anomalias, entrada
}

func datagrama(uuid string, lat, lon float64) []byte {
	b, _ := json.Marshal(map[string]any{"device": map[string]any{"uuid": uuid},
		"timestamp": agoraZig.Format(time.RFC3339Nano), "gps": map[string]any{"latitude": lat, "longitude": lon}})
	return b
}

func TestZigSemUuidOuDesconhecidoEAnomalia(t *testing.T) {
	z, _, _ := zigDeTeste(t, "UUID-REGISTADO")
	_, an := z.processar([]byte(`{"gps":{"latitude":41.45,"longitude":-8.345}}`), agoraZig)
	if an == nil || an.Motivo != mensagens.MotivoSensorDesconhecido {
		t.Fatalf("sem uuid: anomalia = %+v", an)
	}
	// uuid que não está no inventário.
	_, an = z.processar(datagrama("OUTRO", 41.45, -8.345), agoraZig)
	if an == nil || an.Motivo != mensagens.MotivoSensorDesconhecido {
		t.Fatalf("uuid desconhecido: anomalia = %+v", an)
	}
}

func TestZigGeraEntradaESaidaParaFonteRegistada(t *testing.T) {
	z, _, _ := zigDeTeste(t, "UUID-REGISTADO")
	dentro := datagrama("UUID-REGISTADO", 41.45, -8.345)
	fora := datagrama("UUID-REGISTADO", 41.50, -8.345)

	// Primeira posição fixa a zona (dentro); três posições fora geram a SAIDA.
	var itens []Item
	for _, b := range [][]byte{dentro, fora, fora, fora} {
		it, an := z.processar(b, agoraZig)
		if an != nil {
			t.Fatalf("anomalia inesperada: %+v", an)
		}
		itens = append(itens, it...)
	}
	if len(itens) != 1 {
		t.Fatalf("itens = %d; esperado 1 (a SAIDA)", len(itens))
	}
	var ev mensagens.EventoFisico
	if err := json.Unmarshal(itens[0].Bruto, &ev); err != nil {
		t.Fatal(err)
	}
	if ev.TipoEvento != mensagens.EventoSaida || ev.FonteID != "GPS-01" || ev.EspacoID != "ACESSO-N" {
		t.Fatalf("evento = %+v", ev)
	}
	if !strings.HasPrefix(ev.EventoID, "GPS-01-") {
		t.Fatalf("evento_id = %s; esperado prefixo GPS-01-", ev.EventoID)
	}
}

func TestZigPassaPelaCadeiaCompleta(t *testing.T) {
	// O evento gerado pelo ZIG SIM entra na mesma cadeia que o resto: valida-se e publica-se.
	z, _, entrada := zigDeTeste(t, "UUID-REGISTADO")
	prod := &produtorFalso{}
	reg := newRegistoTeste()
	inv := z.inventario
	cfg := ConfigValidacao{ToleranciaFuturo: 2 * time.Second, IdadeMaxima: 24 * time.Hour, Rel: relogio.Real()}
	cad := novaCadeia(entrada, 10, slog.New(slog.NewTextHandler(io.Discard, nil)), novoPublicador(prod, reg, slog.New(slog.NewTextHandler(io.Discard, nil))),
		&Validador{Inventario: inv, Config: cfg, Reg: reg})
	feita := cad.Executar(context.Background())

	// O instante do datagrama tem de estar no intervalo de tolerância: usa-se o instante real.
	agora := time.Now().UTC()
	fora := func() []byte {
		b, _ := json.Marshal(map[string]any{"device": map[string]any{"uuid": "UUID-REGISTADO"},
			"timestamp": agora.Format(time.RFC3339Nano), "gps": map[string]any{"latitude": 41.50, "longitude": -8.345}})
		return b
	}
	dentro := func() []byte {
		b, _ := json.Marshal(map[string]any{"device": map[string]any{"uuid": "UUID-REGISTADO"},
			"timestamp": agora.Format(time.RFC3339Nano), "gps": map[string]any{"latitude": 41.45, "longitude": -8.345}})
		return b
	}
	z.estados = map[string]*Histerese{}
	for _, b := range [][]byte{dentro(), fora(), fora(), fora()} {
		it, _ := z.processar(b, agora)
		for _, i := range it {
			entrada <- i
		}
	}
	close(entrada)
	<-feita

	var eventos int
	for _, p := range prod.lista() {
		if p.topico == mensagens.TopicoEventosValidados {
			eventos++
			if ev := p.payload.(*mensagens.EventoValidado); ev.TipoEvento != mensagens.EventoSaida || ev.Estado != "" {
				t.Fatalf("evento validado = %+v", ev)
			}
		}
	}
	if eventos != 1 {
		t.Fatalf("eventos publicados = %d; esperado 1", eventos)
	}
}
