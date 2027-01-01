package mensagens

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNovoIDTemVintESeisCaracteresDoAlfabeto(t *testing.T) {
	agora := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	vistos := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		id := NovoID(agora)
		if len(id) != 26 {
			t.Fatalf("NovoID(%q) tem %d caracteres, esperado 26", id, len(id))
		}
		for _, c := range id {
			if !strings.ContainsRune(alfabetoCrockford, c) {
				t.Fatalf("NovoID(%q) tem o caractere %q fora do alfabeto Crockford", id, c)
			}
		}
		if vistos[id] {
			t.Fatalf("NovoID repetiu %q em 1000 chamadas", id)
		}
		vistos[id] = true
	}
}

func TestNovoIDCodificaOTempoComoNoULID(t *testing.T) {
	// Vetor do exemplo da especificação ULID: 1469918176385 ms codifica-se como "01ARYZ6S41" nos primeiros 10 caracteres.
	id := NovoID(time.UnixMilli(1469918176385))
	if !strings.HasPrefix(id, "01ARYZ6S41") {
		t.Fatalf("NovoID(1469918176385 ms) = %q; os 10 primeiros caracteres deviam ser 01ARYZ6S41", id)
	}
}

func TestNovoIDOrdenaPorTempo(t *testing.T) {
	base := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	anterior := ""
	for i := 0; i < 50; i++ {
		id := NovoID(base.Add(time.Duration(i) * time.Millisecond))
		if anterior != "" && id <= anterior {
			t.Fatalf("o ID %q (ms %d) não é maior que o anterior %q", id, i, anterior)
		}
		anterior = id
	}
}

func TestNovoEnvelopePreencheCamposEmUTCComMilissegundos(t *testing.T) {
	agora := time.Date(2026, 12, 17, 11, 30, 0, 123456789, time.FixedZone("WET", 3600))
	env, err := NovoEnvelope(TipoAlerta, "c6-gestao-indicadores", "c6-1", map[string]string{"x": "y"}, agora)
	if err != nil {
		t.Fatalf("NovoEnvelope: %v", err)
	}
	if len(env.MensagemID) != 26 {
		t.Errorf("MensagemID = %q, esperado ULID de 26 caracteres", env.MensagemID)
	}
	if env.Tipo != TipoAlerta || env.VersaoEsquema != 1 || env.Origem != "c6-gestao-indicadores" || env.Instancia != "c6-1" {
		t.Errorf("cabeçalho inesperado: %+v", env)
	}
	if env.CriadoEm.Location() != time.UTC {
		t.Errorf("CriadoEm não está em UTC: %v", env.CriadoEm.Location())
	}
	if env.CriadoEm.Nanosecond() != 123000000 {
		t.Errorf("CriadoEm tem %d ns, esperado truncado ao milissegundo (123000000)", env.CriadoEm.Nanosecond())
	}
	if string(env.Payload) != `{"x":"y"}` {
		t.Errorf("payload = %s", env.Payload)
	}
	if env.CorrelacaoID != "" {
		t.Errorf("correlacao_id devia estar vazio, é %q", env.CorrelacaoID)
	}
}

func TestDesembrulharRecusaTipoErrado(t *testing.T) {
	env, _ := NovoEnvelope(TipoAlerta, "c6", "c6-1", map[string]int{"a": 1}, time.Now())
	var destino map[string]int
	if err := Desembrulhar(env, TipoEventoValidado, &destino); err == nil {
		t.Fatal("Desembrulhar aceitou um tipo diferente do esperado")
	}
}

func TestDesembrulharRecusaVersaoDiferenteDeUm(t *testing.T) {
	env, _ := NovoEnvelope(TipoAlerta, "c6", "c6-1", map[string]int{"a": 1}, time.Now())
	env.VersaoEsquema = 2
	var destino map[string]int
	if err := Desembrulhar(env, TipoAlerta, &destino); err == nil {
		t.Fatal("Desembrulhar aceitou versao_esquema 2")
	}
	env.VersaoEsquema = 0
	if err := Desembrulhar(env, TipoAlerta, &destino); err == nil {
		t.Fatal("Desembrulhar aceitou versao_esquema 0")
	}
}

func TestDesembrulharLePayloadDoExemplo(t *testing.T) {
	var env Envelope
	if err := json.Unmarshal(lerTestdata(t, "envelope_evento_validado.json"), &env); err != nil {
		t.Fatalf("ler envelope de exemplo: %v", err)
	}
	var ev EventoValidado
	if err := Desembrulhar(env, TipoEventoValidado, &ev); err != nil {
		t.Fatalf("Desembrulhar: %v", err)
	}
	if ev.EventoID != "EV-000123" || ev.EspacoID != "CAIS01" {
		t.Errorf("payload lido incorretamente: %+v", ev)
	}
}
