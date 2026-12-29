package main

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func envelope(t *testing.T, tipo string, payload any) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "teste", "1", payload, fimTeste)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func estado(t *testing.T, j *Janela, espaco string, e mensagens.EstadoEspaco, quando time.Time) {
	t.Helper()
	msg := mensagens.EstadoEspacoMsg{EspacoID: espaco, Estado: e, SyncStatus: mensagens.SincSincronizado, AlteradoEm: quando}
	if err := j.Aplicar(mensagens.TopicoEstado, envelope(t, mensagens.TipoEstadoEspaco, msg)); err != nil {
		t.Fatal(err)
	}
}

func TestIndicJanelaSoAsTransicoesAbremEFecham(t *testing.T) {
	j := NovaJanela()
	estado(t, j, "CAIS01", mensagens.EspacoLivre, em("09:00"))
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("09:10"))
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("09:20")) // republicação sem mudança
	estado(t, j, "CAIS01", mensagens.EspacoLivre, em("09:30"))
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("09:25")) // fora de ordem: ignorado
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("09:40"))
	estado(t, j, "CAIS01", mensagens.EspacoDesconhecido, em("09:50"))

	ivs := j.Copia().Ocupacao["CAIS01"]
	if len(ivs) != 2 {
		t.Fatalf("intervalos: %+v", ivs)
	}
	if a := ivs[0]; !a.Inicio.Equal(em("09:10")) || !a.Fim.Equal(em("09:30")) || !a.Libertado || !a.InicioConhecido {
		t.Errorf("primeiro: %+v", a)
	}
	if b := ivs[1]; !b.Inicio.Equal(em("09:40")) || !b.Fim.Equal(em("09:50")) || b.Libertado {
		t.Errorf("segundo (fechado por DESCONHECIDO, sem permanência): %+v", b)
	}
}

func TestIndicJanelaPrimeiroEstadoOcupadoTemInicioDesconhecido(t *testing.T) {
	j := NovaJanela()
	estado(t, j, "CAIS02", mensagens.EspacoOcupado, em("09:00"))
	estado(t, j, "CAIS02", mensagens.EspacoLivre, em("09:30"))
	if iv := j.Copia().Ocupacao["CAIS02"][0]; iv.InicioConhecido {
		t.Errorf("a ocupação já vinha de trás: %+v", iv)
	}
}

func TestIndicJanelaRemocaoETipoNaConfiguracao(t *testing.T) {
	j := NovaJanela()
	config := func(versao int, removido bool, tipo mensagens.TipoEspaco) {
		dados := []byte(`{"espaco_id":"X1","tipo":"` + string(tipo) + `","designacao":"X1","zona":"NORTE","capacidade":1,"tipos_viatura":[],"estado_operacional":"ATIVO"}`)
		e := mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "X1", Versao: versao, Removido: removido, Dados: dados}
		if err := j.Aplicar(mensagens.TopicoConfiguracao, envelope(t, mensagens.TipoElementoConfiguracao, e)); err != nil {
			t.Fatal(err)
		}
	}
	config(1, false, mensagens.EspacoCais)
	if e, ok := j.Copia().Espacos["X1"]; !ok || e.Zona != "NORTE" {
		t.Fatalf("cais X1 em falta: %+v", j.Copia().Espacos)
	}
	config(1, true, mensagens.EspacoCais) // versão repetida: ignorada
	if _, ok := j.Copia().Espacos["X1"]; !ok {
		t.Fatal("uma versão repetida não pode remover")
	}
	config(2, false, mensagens.EspacoAcesso)
	if _, ok := j.Copia().Espacos["X1"]; ok {
		t.Fatal("um acesso não entra nos indicadores")
	}
}

func TestIndicJanelaDescartaOQueJaNaoServe(t *testing.T) {
	j := NovaJanela()
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("08:00"))
	estado(t, j, "CAIS01", mensagens.EspacoLivre, em("08:30"))
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("08:40")) // aberto: fica
	j.Aplicar(mensagens.TopicoEventosValidados, envelope(t, mensagens.TipoEventoValidado, mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{EventoID: "E1", FonteID: "F", EspacoID: "ACESSO-N", TipoEvento: mensagens.EventoEntrada, Timestamp: em("08:50")}}))
	j.Aplicar(mensagens.TopicoAnomalias, envelope(t, mensagens.TipoAnomalia, mensagens.Anomalia{
		AnomaliaID: "N1", Motivo: mensagens.MotivoSensorDesconhecido, Origem: "c1", DetetadoEm: em("09:10")}))

	j.Descartar(em("09:00"))
	d := j.Copia()
	if ivs := d.Ocupacao["CAIS01"]; len(ivs) != 1 || ivs[0].Fim != nil {
		t.Errorf("só o intervalo aberto devia ficar: %+v", ivs)
	}
	if len(d.Entradas) != 0 || len(d.Anomalias) != 1 {
		t.Errorf("entradas %d (esperava 0), anomalias %d (esperava 1)", len(d.Entradas), len(d.Anomalias))
	}
}

func TestIndicJanelaCopiaEIndependente(t *testing.T) {
	j := NovaJanela()
	estado(t, j, "CAIS01", mensagens.EspacoOcupado, em("09:00"))
	estado(t, j, "CAIS01", mensagens.EspacoLivre, em("09:30"))
	d := j.Copia()
	*d.Ocupacao["CAIS01"][0].Fim = em("10:00")
	if f := j.Copia().Ocupacao["CAIS01"][0].Fim; !f.Equal(em("09:30")) {
		t.Errorf("a cópia mexeu na janela: %s", f)
	}
}
