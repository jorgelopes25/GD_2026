package main

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func txt(s string) *string   { return &s }
func num(v float64) *float64 { return &v }

// regrasIniciais são as do 15_regras_iniciais.sql.
func regrasIniciais() map[string]acessobd.RegraAlerta {
	rs := []acessobd.RegraAlerta{
		{RegraID: "OCUPACAO_ALTA", Nome: "Ocupação alta dos cais", Tipo: acessobd.RegraLimiar, Metrica: "taxa_ocupacao",
			Ambito: txt("TIPO:CAIS"), Operador: txt(">="), Limiar: num(90), DuracaoS: 120, Severidade: mensagens.SeveridadeAviso},
		{RegraID: "SATURACAO_PREVISTA", Nome: "Saturação prevista dos cais", Tipo: acessobd.RegraEvento, Metrica: MetricaSaturacao,
			Ambito: txt("TIPO:CAIS"), Severidade: mensagens.SeveridadeAviso},
		{RegraID: "CONFLITO_CAIS", Nome: "Conflito num cais", Tipo: acessobd.RegraEvento, Metrica: MetricaConflito, Severidade: mensagens.SeveridadeCritico},
		{RegraID: "SEM_ESPACO", Nome: "Serviço sem cais", Tipo: acessobd.RegraEvento, Metrica: MetricaSemEspaco, Severidade: mensagens.SeveridadeCritico},
		{RegraID: "FONTE_INDISPONIVEL", Nome: "Sensor indisponível", Tipo: acessobd.RegraEvento, Metrica: MetricaIndisponivel, Severidade: mensagens.SeveridadeAviso},
		{RegraID: "ESCALAS_INDISPONIVEIS", Nome: "Escalas horárias indisponíveis", Tipo: acessobd.RegraEvento,
			Metrica: "anomalia.FONTE_INDISPONIVEL.ESCALAS", Severidade: mensagens.SeveridadeAviso},
		{RegraID: "ANOMALIAS_ELEVADAS", Nome: "Muitas anomalias na última hora", Tipo: acessobd.RegraLimiar, Metrica: "anomalias",
			Ambito: txt("TERMINAL"), Operador: txt(">"), Limiar: num(50), Severidade: mensagens.SeveridadeInfo},
	}
	out := map[string]acessobd.RegraAlerta{}
	for _, r := range rs {
		r.Versao, r.Ativa, r.CriadaPor = 1, true, "SISTEMA"
		out[r.RegraID] = r
	}
	return out
}

func indicador(nome, ambito string, valor float64) mensagens.Indicador {
	return mensagens.Indicador{Nome: nome, Ambito: ambito, Valor: valor, Unidade: "%", PeriodoInicio: t0.Add(-time.Hour), PeriodoFim: t0, CalculadoEm: t0}
}

func TestRegraLimiarRespeitaADuracao(t *testing.T) {
	regras := regrasIniciais()
	desde := map[Chave]time.Time{}
	alta := []mensagens.Indicador{indicador("taxa_ocupacao", "TIPO:CAIS", 92.5), indicador("taxa_ocupacao", "TIPO:LUGAR", 99)}
	k := Chave{"OCUPACAO_ALTA", "TIPO:CAIS"}

	if d := AvaliarLimiares(regras, alta, desde, t0); len(d) != 0 {
		t.Fatalf("disparou logo: %+v", d)
	}
	if d := AvaliarLimiares(regras, alta, desde, t0.Add(119*time.Second)); len(d) != 0 {
		t.Fatalf("disparou antes dos 120 s: %+v", d)
	}
	d := AvaliarLimiares(regras, alta, desde, t0.Add(120*time.Second))
	if len(d) != 1 || d[0].Regra.RegraID != "OCUPACAO_ALTA" || d[0].Referencia != "TIPO:CAIS" {
		t.Fatalf("aos 120 s: %+v", d)
	}
	if d[0].Descricao != "taxa_ocupacao em TIPO:CAIS: 92,5 % (condição >= 90 % durante 2m0s)" {
		t.Errorf("descrição: %q", d[0].Descricao)
	}
	// A condição deixa de se verificar: sai de desde (o alerta resolve-se) e a contagem recomeça.
	AvaliarLimiares(regras, []mensagens.Indicador{indicador("taxa_ocupacao", "TIPO:CAIS", 89.9)}, desde, t0.Add(150*time.Second))
	if _, ok := desde[k]; ok {
		t.Fatal("a condição já não se verifica")
	}
	if d := AvaliarLimiares(regras, alta, desde, t0.Add(160*time.Second)); len(d) != 0 {
		t.Fatalf("a duração tem de ser seguida: %+v", d)
	}
}

func TestRegraLimiarSemDuracaoDisparaLogo(t *testing.T) {
	d := AvaliarLimiares(regrasIniciais(), []mensagens.Indicador{indicador("anomalias", "TERMINAL", 51), indicador("anomalias", "FONTE:X", 60)},
		map[Chave]time.Time{}, t0)
	if len(d) != 1 || d[0].Regra.RegraID != "ANOMALIAS_ELEVADAS" || d[0].Referencia != "TERMINAL" {
		t.Fatalf("disparos: %+v", d)
	}
	if d := AvaliarLimiares(regrasIniciais(), []mensagens.Indicador{indicador("anomalias", "TERMINAL", 50)}, map[Chave]time.Time{}, t0); len(d) != 0 {
		t.Fatalf("50 não é > 50: %+v", d)
	}
}

func TestRegraLimiarSemAmbitoVeTodosEInativaNaoConta(t *testing.T) {
	regras := map[string]acessobd.RegraAlerta{
		"CAIS_CHEIO": {RegraID: "CAIS_CHEIO", Versao: 1, Nome: "Cais cheio", Tipo: acessobd.RegraLimiar, Metrica: "taxa_ocupacao",
			Operador: txt(">="), Limiar: num(100), Severidade: mensagens.SeveridadeInfo, Ativa: true},
		"DESLIGADA": {RegraID: "DESLIGADA", Versao: 2, Nome: "x", Tipo: acessobd.RegraLimiar, Metrica: "taxa_ocupacao",
			Operador: txt(">"), Limiar: num(0), Severidade: mensagens.SeveridadeInfo, Ativa: false},
	}
	d := AvaliarLimiares(regras, []mensagens.Indicador{indicador("taxa_ocupacao", "ESPACO:CAIS01", 100),
		indicador("taxa_ocupacao", "ESPACO:CAIS02", 40), indicador("taxa_ocupacao", "ESPACO:CAIS03", 100)}, map[Chave]time.Time{}, t0)
	if len(d) != 2 || d[0].Referencia != "ESPACO:CAIS01" || d[1].Referencia != "ESPACO:CAIS03" || d[0].Titulo != "Cais cheio (ESPACO:CAIS01)" {
		t.Fatalf("disparos: %+v", d)
	}
}

func TestRegraCompara(t *testing.T) {
	casos := []struct {
		op   string
		v, l float64
		quer bool
	}{{">", 2, 1, true}, {">", 1, 1, false}, {">=", 1, 1, true}, {"<", 0, 1, true}, {"<=", 2, 1, false}, {"=", 1, 1, true}, {"!=", 1, 2, false}}
	for _, c := range casos {
		if Compara(c.op, c.v, c.l) != c.quer {
			t.Errorf("%v %s %v: esperava %v", c.v, c.op, c.l, c.quer)
		}
	}
}

func TestRegraAcontecimentosDasMensagens(t *testing.T) {
	agora := t0
	atr := &mensagens.Atribuicao{AtribuicaoID: "A1", ServicoID: "S011", EspacoID: "CAIS04", Estado: mensagens.AtribuicaoAtiva}
	fonte := "ESCALAS"
	sensor := "SENSOR-CAIS03"
	casos := []struct {
		nome    string
		topico  string
		tipo    string
		payload any
		quer    []Acontecimento
	}{
		{"conflito", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocConflito, EspacoID: "CAIS03", ServicoID: "S011",
				Descricao: "CAIS03 ocupado para além do previsto; chegada de S011 às 10:42 UTC", OcorridoEm: agora},
			[]Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:CAIS03", Titulo: "Conflito no CAIS03",
				Descricao: "CAIS03 ocupado para além do previsto; chegada de S011 às 10:42 UTC"}}},
		{"sem espaço", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocSemEspaco, ServicoID: "S020", OcorridoEm: agora},
			[]Acontecimento{{Metrica: MetricaSemEspaco, Referencia: "SERVICO:S020", Titulo: "Sem cais para S020",
				Descricao: "sem cais compatível e livre para S020"}}},
		{"decisão confirmada", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocDecisao, Atribuicao: atr, OcorridoEm: agora},
			[]Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:CAIS04", Resolve: true},
				{Metrica: MetricaSemEspaco, Referencia: "SERVICO:S011", Resolve: true}}},
		{"término", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocTermino, Atribuicao: &mensagens.Atribuicao{AtribuicaoID: "A0",
				ServicoID: "S010", EspacoID: "CAIS03", Estado: mensagens.AtribuicaoTerminada}, OcorridoEm: agora},
			[]Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:CAIS03", Resolve: true}}},
		{"atribuição", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocAtribuicao, Atribuicao: atr, OcorridoEm: agora},
			[]Acontecimento{{Metrica: MetricaSemEspaco, Referencia: "SERVICO:S011", Resolve: true}}},
		{"início não interessa", mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg,
			mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocInicio, Atribuicao: atr, OcorridoEm: agora}, nil},
		{"previsão com risco", mensagens.TopicoPrevisoes, mensagens.TipoPrevisao,
			mensagens.Previsao{PrevisaoID: "P", TipoEspaco: mensagens.EspacoCais, CalculadaEm: agora, Pontos: []mensagens.PontoPrevisao{
				{HorizonteMin: 15, OcupacaoPrevista: 8, Capacidade: 12, Taxa: 0.6667},
				{HorizonteMin: 30, OcupacaoPrevista: 11, Capacidade: 12, Taxa: 0.9167, RiscoSaturacao: true}}},
			[]Acontecimento{{Metrica: MetricaSaturacao, Referencia: "TIPO:CAIS", Titulo: "Saturação prevista: cais",
				Descricao: "previstos 11 de 12 ocupados (91,67 %) daqui a 30 min"}}},
		{"previsão sem risco", mensagens.TopicoPrevisoes, mensagens.TipoPrevisao,
			mensagens.Previsao{PrevisaoID: "P", TipoEspaco: mensagens.EspacoCais, CalculadaEm: agora, Pontos: []mensagens.PontoPrevisao{
				{HorizonteMin: 15, OcupacaoPrevista: 8, Capacidade: 12, Taxa: 0.6667}}},
			[]Acontecimento{{Metrica: MetricaSaturacao, Referencia: "TIPO:CAIS", Resolve: true}}},
		{"sensor indisponível", mensagens.TopicoEstado, mensagens.TipoEstadoEspaco,
			mensagens.EstadoEspacoMsg{EspacoID: "CAIS03", Estado: mensagens.EspacoOcupado, SyncStatus: mensagens.SincIndisponivel,
				UltimoEventoEm: ptr(em("10:05")), AlteradoEm: agora},
			[]Acontecimento{{Metrica: MetricaIndisponivel, Referencia: "ESPACO:CAIS03", Titulo: "Sensor indisponível no CAIS03",
				Descricao: "sem eventos das fontes do CAIS03 desde 01/01 às 10:05 UTC"}}},
		{"sensor de volta", mensagens.TopicoEstado, mensagens.TipoEstadoEspaco,
			mensagens.EstadoEspacoMsg{EspacoID: "CAIS03", Estado: mensagens.EspacoOcupado, SyncStatus: mensagens.SincSincronizado, AlteradoEm: agora},
			[]Acontecimento{{Metrica: MetricaIndisponivel, Referencia: "ESPACO:CAIS03", Resolve: true}}},
		{"cais livre resolve o conflito", mensagens.TopicoEstado, mensagens.TipoEstadoEspaco,
			mensagens.EstadoEspacoMsg{EspacoID: "CAIS09", Estado: mensagens.EspacoLivre, SyncStatus: mensagens.SincSincronizado, AlteradoEm: agora},
			[]Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:CAIS09", Resolve: true},
				{Metrica: MetricaIndisponivel, Referencia: "ESPACO:CAIS09", Resolve: true}}},
		{"desatualizado não muda nada", mensagens.TopicoEstado, mensagens.TipoEstadoEspaco,
			mensagens.EstadoEspacoMsg{EspacoID: "CAIS03", Estado: mensagens.EspacoOcupado, SyncStatus: mensagens.SincDesatualizado, AlteradoEm: agora}, nil},
		{"parque não interessa", mensagens.TopicoEstado, mensagens.TipoEstadoParque,
			mensagens.EstadoParqueMsg{ParqueID: "P1", Ocupados: 1, Capacidade: 10, AlteradoEm: agora}, nil},
		{"escalas indisponíveis", mensagens.TopicoAnomalias, mensagens.TipoAnomalia,
			mensagens.Anomalia{AnomaliaID: "N1", Motivo: mensagens.MotivoFonteIndisponivel, Detalhe: "Sistema de Escalas Horárias indisponível",
				Origem: "c1", FonteID: &fonte, DetetadoEm: agora},
			[]Acontecimento{{Metrica: "anomalia.FONTE_INDISPONIVEL.ESCALAS", Referencia: "FONTE:ESCALAS",
				Titulo: "Escalas horárias indisponíveis", Descricao: "Sistema de Escalas Horárias indisponível"}}},
		{"anomalia de sensor", mensagens.TopicoAnomalias, mensagens.TipoAnomalia,
			mensagens.Anomalia{AnomaliaID: "N2", Motivo: mensagens.MotivoDuplicado, Origem: "c1", FonteID: &sensor, DetetadoEm: agora},
			[]Acontecimento{{Metrica: "anomalia.DUPLICADO.SENSOR-CAIS03", Referencia: "FONTE:SENSOR-CAIS03",
				Titulo: "Anomalia DUPLICADO na fonte SENSOR-CAIS03", Descricao: "DUPLICADO"}}},
		{"escala publicada", mensagens.TopicoEscalas, mensagens.TipoEscala, mensagens.Escala{ServicoID: "S001"},
			[]Acontecimento{{Metrica: "anomalia.FONTE_INDISPONIVEL.ESCALAS", Referencia: "FONTE:ESCALAS", Resolve: true}}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := AcontecimentosDe(c.topico, envelope(t, c.tipo, c.payload))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.quer) {
				t.Fatalf("acontecimentos %+v, esperava %+v", got, c.quer)
			}
			for i := range got {
				if got[i] != c.quer[i] {
					t.Errorf("[%d] %+v\n esperava %+v", i, got[i], c.quer[i])
				}
			}
		})
	}
}

func TestRegraEventoComAmbitoSoVeEsseAmbito(t *testing.T) {
	regras := regrasIniciais()
	if rs := RegrasEvento(regras, Acontecimento{Metrica: MetricaSaturacao, Referencia: "TIPO:CAIS"}); len(rs) != 1 {
		t.Errorf("TIPO:CAIS: %d regras", len(rs))
	}
	if rs := RegrasEvento(regras, Acontecimento{Metrica: MetricaSaturacao, Referencia: "TIPO:LUGAR"}); len(rs) != 0 {
		t.Errorf("TIPO:LUGAR: %d regras", len(rs))
	}
	r := regras["CONFLITO_CAIS"]
	r.Ativa = false
	regras["CONFLITO_CAIS"] = r
	if rs := RegrasEvento(regras, Acontecimento{Metrica: MetricaConflito, Referencia: "ESPACO:CAIS03"}); len(rs) != 0 {
		t.Error("uma regra inativa não dispara")
	}
	if ids := RegrasComMetrica(regras, MetricaConflito); len(ids) != 1 {
		t.Error("mas os seus alertas resolvem-se na mesma")
	}
}

func TestRegraInstanteComDiaSoNoutroDia(t *testing.T) {
	ref := time.Date(2026, 12, 29, 13, 39, 0, 0, time.UTC)
	if s := instante(time.Date(2026, 12, 29, 13, 10, 0, 0, time.UTC), ref); s != "as 13:10 UTC" {
		t.Errorf("mesmo dia: %q", s)
	}
	if s := instante(time.Date(2026, 12, 28, 15, 48, 0, 0, time.UTC), ref); s != "28/12 às 15:48 UTC" {
		t.Errorf("outro dia: %q", s)
	}
}
