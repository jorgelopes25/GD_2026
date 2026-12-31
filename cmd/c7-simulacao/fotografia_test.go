package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func envelope(t *testing.T, tipo string, payload any) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "teste", "t", payload, t0)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func elemento(t *testing.T, id string, versao int, removido bool) mensagens.Envelope {
	dados, _ := json.Marshal(cais(id))
	return envelope(t, mensagens.TipoElementoConfiguracao, mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: id, Versao: versao, Removido: removido, Dados: dados})
}

func estadoDe(t *testing.T, id string, e mensagens.EstadoEspaco) mensagens.Envelope {
	return envelope(t, mensagens.TipoEstadoEspaco, mensagens.EstadoEspacoMsg{EspacoID: id, Estado: e, SyncStatus: mensagens.SincSincronizado, AlteradoEm: t0})
}

func TestFotografiaFicaComOUltimoDeCada(t *testing.T) {
	f := NovoFotografo()
	viatura := "P-0123456789abcdef"
	s1 := escala("S1", 10, 20, "CAIS01")
	s1.ViaturaID = &viatura
	s1Nova := s1
	s1Nova.PartidaPrevista = t0.Add(25 * time.Minute)
	for _, env := range []mensagens.Envelope{
		elemento(t, "CAIS02", 1, false), elemento(t, "CAIS01", 1, false), elemento(t, "CAIS03", 1, false), elemento(t, "CAIS03", 2, true),
		elemento(t, "CAIS03", 1, false), // releitura de uma versão antiga: não ressuscita o cais
		estadoDe(t, "CAIS01", mensagens.EspacoOcupado), estadoDe(t, "CAIS01", mensagens.EspacoLivre), estadoDe(t, "CAIS02", mensagens.EspacoOcupado),
		estadoDe(t, "CAIS03", mensagens.EspacoOcupado),
		envelope(t, mensagens.TipoEscala, s1), envelope(t, mensagens.TipoEscala, s1Nova),
		envelope(t, mensagens.TipoEscala, escala("PASSADA", -20, -10, "")), envelope(t, mensagens.TipoEscala, escala("EM_CURSO", -5, 5, "CAIS02")),
		envelope(t, mensagens.TipoEscala, escala("LONGE", 24*60, 24*60+10, "")),
	} {
		if err := f.Aplicar(env); err != nil {
			t.Fatal(err)
		}
	}
	r, err := f.Fotografar(t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Espacos) != 2 || r.Espacos[0].EspacoID != "CAIS01" || r.Espacos[1].EspacoID != "CAIS02" {
		t.Errorf("espaços: %+v", r.Espacos)
	}
	if len(r.Estados) != 2 || r.Estados["CAIS01"] != mensagens.EspacoLivre || r.Estados["CAIS02"] != mensagens.EspacoOcupado {
		t.Errorf("estados: %v", r.Estados)
	}
	if len(r.Escalas) != 2 || r.Escalas[0].ServicoID != "EM_CURSO" || r.Escalas[1].ServicoID != "S1" || !r.Escalas[1].PartidaPrevista.Equal(s1Nova.PartidaPrevista) {
		t.Errorf("escalas: %+v", r.Escalas)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), viatura) {
		t.Error("a fotografia leva o identificador da viatura")
	}
}

func TestFotografiaSemCaisEErro(t *testing.T) {
	if _, err := NovoFotografo().Fotografar(t0); err == nil {
		t.Error("uma topologia sem cais devia dar erro")
	}
}

func TestLerParametros(t *testing.T) {
	f := foto([]mensagens.Espaco{cais("CAIS01"), cais("CAIS02"), {EspacoID: "LUG001", Tipo: mensagens.EspacoLugar}}, nil)
	p, err := LerParametros(json.RawMessage(`{"duracao":"4h","multiplicador_chegadas":1.5,"espacos_fechados":["CAIS02","CAIS01","CAIS02"],"atraso_partida_medio":"5m","atraso_partida_prob":0.2}`), f)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(p); string(b) != `{"duracao":"4h0m0s","multiplicador_chegadas":1.5,"espacos_fechados":["CAIS01","CAIS02"],"atraso_partida_medio":"5m0s","atraso_partida_prob":0.2}` {
		t.Errorf("parâmetros: %s", b)
	}
	if p, err := LerParametros(nil, f); err != nil || !p.Neutros() || time.Duration(p.Duracao) != 4*time.Hour {
		t.Errorf("omissões: %+v %v", p, err)
	}
	for _, mau := range []string{`{"duracao":"25h"}`, `{"duracao":"0s"}`, `{"duracao":4}`, `{"duracao":"x"}`, `{"multiplicador_chegadas":0}`, `{"multiplicador_chegadas":11}`,
		`{"espacos_fechados":["CAIS99"]}`, `{"espacos_fechados":["LUG001"]}`, `{"atraso_partida_prob":1.1}`, `{"atraso_partida_prob":-1}`,
		`{"atraso_partida_medio":"-1m"}`, `{"multiplicador":2}`, `[]`} {
		if _, err := LerParametros(json.RawMessage(mau), f); err == nil {
			t.Errorf("%s devia ser recusado", mau)
		}
	}
}
