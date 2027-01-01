package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// instanteDeTeste é "agora" nos testes: o relógio é falso e não avança sozinho.
var instanteDeTeste = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

// cfgDeTeste usa a tolerância e a idade por omissão da T12.
func cfgDeTeste() ConfigValidacao {
	return ConfigValidacao{ToleranciaFuturo: 2 * time.Second, IdadeMaxima: 24 * time.Hour, Rel: relogio.NovoFalso(instanteDeTeste)}
}

// inventarioDeTeste tem dois cais, um acesso, um sensor ativo, um sensor inativo e uma cancela.
func inventarioDeTeste(t *testing.T) *Inventario {
	t.Helper()
	inv := NovoInventario()
	espaco := func(id string) mensagens.Espaco {
		c := 15.0
		return mensagens.Espaco{EspacoID: id, Tipo: mensagens.EspacoCais, Designacao: id, Zona: "NORTE", Capacidade: 1,
			ComprimentoMaxM: &c, TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano}, EstadoOperacional: mensagens.OperacionalAtivo}
	}
	fonte := func(id, esp string, tipo mensagens.TipoFonte, ativa bool) mensagens.Fonte {
		return mensagens.Fonte{FonteID: id, TipoFonte: tipo, EspacoID: esp, Ativa: ativa}
	}
	aplicar(t, inv, elementoEspaco("CAIS01", 1, espaco("CAIS01")))
	aplicar(t, inv, elementoEspaco("CAIS02", 1, espaco("CAIS02")))
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 1, fonte("SENSOR-CAIS01", "CAIS01", mensagens.FonteSensorVaga, true)))
	aplicar(t, inv, elementoFonte("SENSOR-CAIS02", 1, fonte("SENSOR-CAIS02", "CAIS02", mensagens.FonteSensorVaga, false)))
	aplicar(t, inv, elementoFonte("CANCELA-N", 1, fonte("CANCELA-N", "ACESSO-N", mensagens.FonteCancela, true)))
	return inv
}

func aplicar(t *testing.T, inv *Inventario, e mensagens.ElementoConfiguracao) {
	t.Helper()
	if err := inv.Aplicar(e); err != nil {
		t.Fatal(err)
	}
}

func elementoEspaco(id string, v int, e mensagens.Espaco) mensagens.ElementoConfiguracao {
	d, _ := json.Marshal(e)
	return mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: id, Versao: v, Dados: d}
}

func elementoFonte(id string, v int, f mensagens.Fonte) mensagens.ElementoConfiguracao {
	d, _ := json.Marshal(f)
	return mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoFonte, ID: id, Versao: v, Dados: d}
}

// evento monta o JSON de um evento a partir de um mapa, para poder retirar ou trocar campos.
func evento(t *testing.T, mudar func(m map[string]any)) []byte {
	t.Helper()
	m := map[string]any{
		"evento_id":   "EVT-1",
		"fonte_id":    "SENSOR-CAIS01",
		"espaco_id":   "CAIS01",
		"viatura_id":  nil,
		"tipo_evento": "OCUPACAO",
		"estado":      "OCUPADO",
		"timestamp":   instanteDeTeste.Format(time.RFC3339Nano),
	}
	if mudar != nil {
		mudar(m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestValidarTabela(t *testing.T) {
	inv := inventarioDeTeste(t)
	cfg := cfgDeTeste()
	agora := instanteDeTeste

	casos := []struct {
		nome     string
		bruto    []byte
		motivo   mensagens.MotivoAnomalia // vazio: tem de ser válido
		estado   mensagens.EstadoEspaco   // só para os válidos: o estado depois do preenchimento
		ajuste   func(*Inventario)
		recebido time.Time
	}{
		{nome: "válido", bruto: evento(t, nil), estado: mensagens.EspacoOcupado},
		{nome: "estado vazio preenchido com OCUPADO", bruto: evento(t, func(m map[string]any) { delete(m, "estado") }), estado: mensagens.EspacoOcupado},
		{nome: "libertação sem estado fica LIVRE", bruto: evento(t, func(m map[string]any) {
			m["tipo_evento"] = "LIBERTACAO"
			delete(m, "estado")
		}), estado: mensagens.EspacoLivre},
		{nome: "cancela de entrada válida", bruto: evento(t, func(m map[string]any) {
			m["fonte_id"], m["espaco_id"], m["tipo_evento"] = "CANCELA-N", "ACESSO-N", "ENTRADA"
			delete(m, "estado")
		}), estado: ""},
		{nome: "1: JSON inválido", bruto: []byte("{nao json"), motivo: mensagens.MotivoJSONInvalido},
		{nome: "2: campo obrigatório em falta", bruto: evento(t, func(m map[string]any) { delete(m, "espaco_id") }), motivo: mensagens.MotivoCampoEmFalta},
		{nome: "2: tipo de evento desconhecido", bruto: evento(t, func(m map[string]any) { m["tipo_evento"] = "PASSAGEM" }), motivo: mensagens.MotivoValorInvalido},
		{nome: "2: estado incoerente com o tipo", bruto: evento(t, func(m map[string]any) { m["tipo_evento"] = "LIBERTACAO" }), motivo: mensagens.MotivoValorInvalido},
		{nome: "3: evento_id com mais de 64 caracteres", bruto: evento(t, func(m map[string]any) { m["evento_id"] = strings.Repeat("a", 65) }), motivo: mensagens.MotivoValorInvalido},
		{nome: "3: evento_id com espaços", bruto: evento(t, func(m map[string]any) { m["evento_id"] = "EVT 1" }), motivo: mensagens.MotivoValorInvalido},
		{nome: "4: timestamp 1 min no futuro", bruto: evento(t, func(m map[string]any) { m["timestamp"] = agora.Add(time.Minute).Format(time.RFC3339Nano) }), motivo: mensagens.MotivoTimestampFuturo},
		{nome: "4: timestamp dentro da tolerância de 2 s", bruto: evento(t, func(m map[string]any) { m["timestamp"] = agora.Add(time.Second).Format(time.RFC3339Nano) }), estado: mensagens.EspacoOcupado},
		{nome: "5: timestamp mais antigo que 24 h", bruto: evento(t, func(m map[string]any) { m["timestamp"] = agora.Add(-25 * time.Hour).Format(time.RFC3339Nano) }), motivo: mensagens.MotivoTimestampAntigo},
		{nome: "6: fonte desconhecida", bruto: evento(t, func(m map[string]any) { m["fonte_id"] = "SENSOR-FANTASMA" }), motivo: mensagens.MotivoSensorDesconhecido},
		{nome: "7: fonte inativa", bruto: evento(t, func(m map[string]any) { m["fonte_id"], m["espaco_id"] = "SENSOR-CAIS02", "CAIS02" }), motivo: mensagens.MotivoFonteInativa},
		{nome: "8: espaço não é o da fonte", bruto: evento(t, func(m map[string]any) { m["espaco_id"] = "CAIS02" }), motivo: mensagens.MotivoEspacoIncoerente},
		{nome: "9: cancela a produzir OCUPACAO", bruto: evento(t, func(m map[string]any) { m["fonte_id"], m["espaco_id"] = "CANCELA-N", "ACESSO-N" }), motivo: mensagens.MotivoTipoIncompativel},
		{nome: "9: sensor de vaga a produzir ENTRADA", bruto: evento(t, func(m map[string]any) { m["tipo_evento"] = "ENTRADA"; delete(m, "estado") }), motivo: mensagens.MotivoTipoIncompativel},
	}

	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			ev, an := Validar(c.bruto, agora, inv, cfg)
			if c.motivo == "" {
				if an != nil {
					t.Fatalf("rejeitado com %s: %s", an.Motivo, an.Detalhe)
				}
				if ev == nil {
					t.Fatal("sem evento validado")
				}
				if ev.ValidadoEm.IsZero() || !ev.RecebidoEm.Equal(agora) {
					t.Fatalf("instantes: recebido %s, validado %s", ev.RecebidoEm, ev.ValidadoEm)
				}
				if c.estado != "" && ev.Estado != c.estado {
					t.Fatalf("estado = %q; esperado %q", ev.Estado, c.estado)
				}
				return
			}
			if an == nil {
				t.Fatalf("aceite; esperado rejeição %s", c.motivo)
			}
			if ev != nil {
				t.Fatal("rejeitado e com evento validado ao mesmo tempo")
			}
			if an.Motivo != c.motivo {
				t.Fatalf("motivo = %s (%s); esperado %s", an.Motivo, an.Detalhe, c.motivo)
			}
			if an.Origem != origemC1 || an.Detalhe == "" || an.AnomaliaID == "" {
				t.Fatalf("anomalia incompleta: %+v", an)
			}
			if !json.Valid(an.PayloadOriginal) {
				t.Fatal("payload_original tem de ser JSON válido")
			}
		})
	}
}

func TestValidarExtraiOsIdentificadoresDaAnomalia(t *testing.T) {
	inv := inventarioDeTeste(t)
	bruto := evento(t, func(m map[string]any) { m["fonte_id"] = "SENSOR-FANTASMA" })
	_, an := Validar(bruto, instanteDeTeste, inv, cfgDeTeste())
	if an == nil || an.FonteID == nil || *an.FonteID != "SENSOR-FANTASMA" {
		t.Fatalf("a anomalia devia trazer fonte_id: %+v", an)
	}
	if an.EventoID == nil || *an.EventoID != "EVT-1" {
		t.Fatal("a anomalia devia trazer evento_id")
	}
	if an.EspacoID == nil || *an.EspacoID != "CAIS01" {
		t.Fatal("a anomalia devia trazer espaco_id")
	}
}

func TestInventarioAlteradoEmTempoRealMudaOResultado(t *testing.T) {
	inv := inventarioDeTeste(t)
	cfg := cfgDeTeste()
	if _, an := Validar(evento(t, nil), instanteDeTeste, inv, cfg); an != nil {
		t.Fatalf("antes da alteração devia ser válido: %s", an.Motivo)
	}
	// Desativar a fonte numa versão nova: o próximo evento tem de ser rejeitado.
	desativada := mensagens.Fonte{FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: false}
	aplicar(t, inv, elementoFonte("SENSOR-CAIS01", 2, desativada))
	if _, an := Validar(evento(t, nil), instanteDeTeste, inv, cfg); an == nil || an.Motivo != mensagens.MotivoFonteInativa {
		t.Fatalf("depois de desativar, motivo = %v; esperado FONTE_INATIVA", an)
	}
}

func TestValidadorContaValidosERejeitados(t *testing.T) {
	inv := inventarioDeTeste(t)
	reg := newRegistoTeste()
	v := &Validador{Inventario: inv, Config: cfgDeTeste(), Reg: reg}
	if v.Nome() != "validador" {
		t.Fatalf("nome = %s", v.Nome())
	}
	entrada := make(chan Item, 2)
	saida := make(chan Item, 2)
	anomalias := make(chan mensagens.Anomalia, 2)
	entrada <- Item{Bruto: evento(t, nil), RecebidoEm: instanteDeTeste}
	entrada <- Item{Bruto: []byte("{nao"), RecebidoEm: instanteDeTeste}
	close(entrada)
	v.Processar(contextoDeTeste(), entrada, saida, anomalias)
	if reg.Contador("validos").Valor() != 1 || reg.Contador("rejeitados_json_invalido").Valor() != 1 {
		t.Fatalf("validos=%d rejeitados_json_invalido=%d", reg.Contador("validos").Valor(), reg.Contador("rejeitados_json_invalido").Valor())
	}
	if len(saida) != 1 || len(anomalias) != 1 {
		t.Fatalf("saida=%d anomalias=%d; esperado 1 e 1", len(saida), len(anomalias))
	}
}
