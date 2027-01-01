package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

type cenarioAlertas struct {
	bd  *c9Falso
	pub *produtorFalso
	rel *relogio.Falso
	al  *Alertas
	cmd *Comandos
}

// novoCenarioAlertas arranca os alertas com as regras iniciais no C9 falso.
func novoCenarioAlertas(t *testing.T) *cenarioAlertas {
	t.Helper()
	bd, pub, rel := novoC9Falso(), &produtorFalso{}, relogio.NovoFalso(t0)
	bd.regras, bd.alertas = map[string][]acessobd.RegraAlerta{}, map[string]mensagens.Alerta{}
	for id, r := range regrasIniciais() {
		bd.regras[id] = []acessobd.RegraAlerta{r}
	}
	al := NovosAlertas(bd, pub, rel, logMudo(), metricas.Novo())
	if err := al.Carregar(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &cenarioAlertas{bd: bd, pub: pub, rel: rel, al: al, cmd: &Comandos{bd: bd, alertas: al, log: logMudo()}}
}

func (c *cenarioAlertas) receber(t *testing.T, topico, tipo string, payload any) error {
	t.Helper()
	return c.al.Tratar(context.Background(), kafka.Mensagem{Topico: topico, Envelope: envelope(t, tipo, payload)})
}

func (c *cenarioAlertas) conflito(t *testing.T, espaco string) {
	t.Helper()
	if err := c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{
		Tipo: mensagens.EventoAlocConflito, EspacoID: espaco, ServicoID: "S011", Descricao: espaco + " ocupado sem reserva", OcorridoEm: t0}); err != nil {
		t.Fatal(err)
	}
}

func (c *cenarioAlertas) comando(t *testing.T, nome string, params any) mensagens.RespostaGestor {
	t.Helper()
	b, _ := json.Marshal(params)
	return c.cmd.tratadores()[nome](context.Background(), mensagens.ComandoGestor{Comando: nome, Utilizador: "gestor1", Parametros: b})
}

// estados devolve a sequência de estados publicados para (regra, referência).
func (c *cenarioAlertas) estados(regra, ref string) []mensagens.EstadoAlerta {
	var out []mensagens.EstadoAlerta
	for _, a := range c.pub.alertas {
		if a.RegraID == regra && a.Referencia == ref {
			out = append(out, a.Estado)
		}
	}
	return out
}

func iguais(a, b []mensagens.EstadoAlerta) bool {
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

func TestAlertaConflitoSemRepeticoesEResolvidoPelaDecisao(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.conflito(t, "CAIS03")
	c.conflito(t, "CAIS03") // a mesma condição: não repete
	if len(c.bd.alertas) != 1 || len(c.pub.alertas) != 1 {
		t.Fatalf("gravados %d, publicados %d; esperava 1 e 1", len(c.bd.alertas), len(c.pub.alertas))
	}
	a := c.pub.alertas[0]
	if a.Severidade != mensagens.SeveridadeCritico || a.Titulo != "Conflito no CAIS03" || a.Descricao != "CAIS03 ocupado sem reserva" || a.RegraVersao != 1 {
		t.Errorf("alerta: %+v", a)
	}
	// Uma DECISAO noutro cais não resolve; a do CAIS03 (a original realocada) resolve.
	for _, espaco := range []string{"CAIS04", "CAIS03"} {
		if err := c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{
			Tipo: mensagens.EventoAlocDecisao, Atribuicao: &mensagens.Atribuicao{AtribuicaoID: "A-" + espaco, ServicoID: "S011",
				EspacoID: espaco, Estado: mensagens.AtribuicaoRealocada}, OcorridoEm: t0}); err != nil {
			t.Fatal(err)
		}
	}
	if e := c.estados("CONFLITO_CAIS", "ESPACO:CAIS03"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaResolvido}) {
		t.Fatalf("estados publicados: %v", e)
	}
	c.conflito(t, "CAIS03") // depois de resolvido, um conflito novo é um alerta novo
	if len(c.bd.alertas) != 2 {
		t.Errorf("%d alertas gravados, esperava 2", len(c.bd.alertas))
	}
}

func TestAlertaConflitoResolvidoPeloTermino(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.conflito(t, "CAIS03")
	c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocTermino,
		Atribuicao: &mensagens.Atribuicao{AtribuicaoID: "A0", ServicoID: "S010", EspacoID: "CAIS03", Estado: mensagens.AtribuicaoTerminada}, OcorridoEm: t0})
	if len(c.al.Abertos()) != 0 {
		t.Fatalf("abertos: %+v", c.al.Abertos())
	}
}

func TestAlertaFonteIndisponivelAteSincronizar(t *testing.T) {
	c := novoCenarioAlertas(t)
	estado := func(s mensagens.SyncStatus) {
		if err := c.receber(t, mensagens.TopicoEstado, mensagens.TipoEstadoEspaco, mensagens.EstadoEspacoMsg{EspacoID: "CAIS05",
			Estado: mensagens.EspacoLivre, SyncStatus: s, AlteradoEm: t0}); err != nil {
			t.Fatal(err)
		}
	}
	estado(mensagens.SincIndisponivel)
	estado(mensagens.SincIndisponivel)
	estado(mensagens.SincDesatualizado) // ainda não voltou
	if n := len(c.al.Abertos()); n != 1 {
		t.Fatalf("%d abertos", n)
	}
	estado(mensagens.SincSincronizado)
	if e := c.estados("FONTE_INDISPONIVEL", "ESPACO:CAIS05"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaResolvido}) {
		t.Fatalf("estados: %v", e)
	}
}

func TestAlertaSaturacaoPrevistaEnquantoHaRisco(t *testing.T) {
	c := novoCenarioAlertas(t)
	previsao := func(risco bool) {
		c.receber(t, mensagens.TopicoPrevisoes, mensagens.TipoPrevisao, mensagens.Previsao{PrevisaoID: "P", TipoEspaco: mensagens.EspacoCais,
			CalculadaEm: t0, Pontos: []mensagens.PontoPrevisao{{HorizonteMin: 30, OcupacaoPrevista: 12, Capacidade: 12, Taxa: 1, RiscoSaturacao: risco}}})
	}
	previsao(true)
	previsao(true)
	previsao(false)
	if e := c.estados("SATURACAO_PREVISTA", "TIPO:CAIS"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaResolvido}) {
		t.Fatalf("estados: %v", e)
	}
}

func TestAlertaEscalasESemEspaco(t *testing.T) {
	c := novoCenarioAlertas(t)
	fonte := "ESCALAS"
	c.receber(t, mensagens.TopicoAnomalias, mensagens.TipoAnomalia, mensagens.Anomalia{AnomaliaID: "N1", Motivo: mensagens.MotivoFonteIndisponivel,
		Origem: "c1", FonteID: &fonte, DetetadoEm: t0})
	c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocSemEspaco,
		ServicoID: "S020", OcorridoEm: t0})
	if n := len(c.al.Abertos()); n != 2 {
		t.Fatalf("%d abertos, esperava 2", n)
	}
	c.receber(t, mensagens.TopicoEscalas, mensagens.TipoEscala, mensagens.Escala{ServicoID: "S001"})
	c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocAtribuicao,
		Atribuicao: &mensagens.Atribuicao{AtribuicaoID: "A9", ServicoID: "S020", EspacoID: "CAIS07", Estado: mensagens.AtribuicaoAtiva}, OcorridoEm: t0})
	if n := len(c.al.Abertos()); n != 0 {
		t.Fatalf("%d abertos depois de as escalas voltarem e o S020 ter cais", n)
	}
	if e := c.estados("ESCALAS_INDISPONIVEIS", "FONTE:ESCALAS"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaResolvido}) {
		t.Errorf("escalas: %v", e)
	}
}

func TestAlertaLimiarComDuracaoEResolucao(t *testing.T) {
	c := novoCenarioAlertas(t)
	ctx := context.Background()
	ciclo := func(taxa float64) {
		t.Helper()
		if err := c.al.AvaliarIndicadores(ctx, []mensagens.Indicador{indicador("taxa_ocupacao", "TIPO:CAIS", taxa)}); err != nil {
			t.Fatal(err)
		}
	}
	ciclo(95)
	c.rel.Avancar(60 * time.Second)
	ciclo(95)
	if len(c.pub.alertas) != 0 {
		t.Fatal("disparou antes dos 120 s")
	}
	c.rel.Avancar(60 * time.Second)
	ciclo(95)
	c.rel.Avancar(30 * time.Second)
	ciclo(96)
	if e := c.estados("OCUPACAO_ALTA", "TIPO:CAIS"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo}) {
		t.Fatalf("estados depois de 120 s: %v", e)
	}
	ciclo(80)
	if e := c.estados("OCUPACAO_ALTA", "TIPO:CAIS"); !iguais(e, []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaResolvido}) {
		t.Fatalf("estados depois de baixar: %v", e)
	}
}

func TestAlertaLimiarNaoResolveAlertasDeEventos(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.conflito(t, "CAIS03")
	c.al.AvaliarIndicadores(context.Background(), nil)
	if len(c.al.Abertos()) != 1 {
		t.Fatal("um ciclo de indicadores não resolve um conflito")
	}
}

func TestAlertaReconhecerDuasVezesEConflito(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.conflito(t, "CAIS03")
	id := c.pub.alertas[0].AlertaID
	r := c.comando(t, "alertas.reconhecer", map[string]string{"alerta_id": id})
	if !r.Sucesso {
		t.Fatalf("reconhecer: %+v", r)
	}
	if ultimo := c.pub.alertas[len(c.pub.alertas)-1]; ultimo.Estado != mensagens.AlertaReconhecido {
		t.Errorf("publicado %s", ultimo.Estado)
	}
	if r := c.comando(t, "alertas.reconhecer", map[string]string{"alerta_id": id}); r.Sucesso || r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("segunda vez: %+v", r)
	}
	if r := c.comando(t, "alertas.reconhecer", map[string]string{"alerta_id": "NAO-EXISTE"}); r.Codigo != mensagens.CodigoNaoEncontrado {
		t.Errorf("inexistente: %+v", r)
	}
	// Reconhecido continua aberto (não repete) e resolve-se de RECONHECIDO.
	c.conflito(t, "CAIS03")
	c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocTermino,
		EspacoID: "CAIS03", OcorridoEm: t0})
	want := []mensagens.EstadoAlerta{mensagens.AlertaAtivo, mensagens.AlertaReconhecido, mensagens.AlertaResolvido}
	if e := c.estados("CONFLITO_CAIS", "ESPACO:CAIS03"); !iguais(e, want) {
		t.Fatalf("estados: %v", e)
	}
}

func TestRegraNovaVersaoUsadaNoCicloSeguinte(t *testing.T) {
	c := novoCenarioAlertas(t)
	ctx := context.Background()
	inds := []mensagens.Indicador{indicador("anomalias", "TERMINAL", 60)}
	c.al.AvaliarIndicadores(ctx, inds)
	if len(c.al.Abertos()) != 1 {
		t.Fatal("ANOMALIAS_ELEVADAS devia disparar com 60 > 50")
	}
	r := c.comando(t, "regras.gravar", map[string]any{"id": "ANOMALIAS_ELEVADAS", "regra": map[string]any{
		"nome": "Muitas anomalias na última hora", "tipo": "LIMIAR", "metrica": "anomalias", "ambito": "TERMINAL",
		"operador": ">", "limiar": 100, "severidade": "INFO", "versao_esperada": 1}})
	if !r.Sucesso {
		t.Fatalf("gravar: %+v", r)
	}
	var gravada acessobd.RegraAlerta
	json.Unmarshal(r.Dados, &gravada)
	if gravada.Versao != 2 || gravada.CriadaPor != "gestor1" || !gravada.Ativa || len(c.bd.regras["ANOMALIAS_ELEVADAS"]) != 2 {
		t.Fatalf("versão gravada: %+v (%d versões)", gravada, len(c.bd.regras["ANOMALIAS_ELEVADAS"]))
	}
	c.al.AvaliarIndicadores(ctx, inds) // 60 já não é > 100
	if len(c.al.Abertos()) != 0 {
		t.Fatal("com a versão 2 o alerta resolve-se")
	}
	c.al.AvaliarIndicadores(ctx, []mensagens.Indicador{indicador("anomalias", "TERMINAL", 101)})
	if a := c.al.Abertos(); len(a) != 1 || a[0].RegraVersao != 2 {
		t.Fatalf("alerta com a versão 2: %+v", a)
	}
}

func TestRegraGravarValidaEVersoes(t *testing.T) {
	c := novoCenarioAlertas(t)
	limiar := map[string]any{"nome": "x", "tipo": "LIMIAR", "metrica": "taxa_ocupacao", "operador": ">=", "limiar": 80, "severidade": "AVISO"}
	casos := []struct {
		nome   string
		params map[string]any
		codigo mensagens.CodigoResposta
	}{
		{"versão desatualizada", map[string]any{"id": "OCUPACAO_ALTA", "regra": limiar, "versao_esperada": 0}, mensagens.CodigoConflito},
		{"editar sem versão", map[string]any{"id": "OCUPACAO_ALTA", "regra": limiar}, mensagens.CodigoInvalido},
		{"nova com id existente", map[string]any{"regra": comID(limiar, "OCUPACAO_ALTA")}, mensagens.CodigoConflito},
		{"limiar sem operador", map[string]any{"regra": map[string]any{"regra_id": "NOVA", "nome": "x", "tipo": "LIMIAR",
			"metrica": "m", "limiar": 1, "severidade": "INFO"}}, mensagens.CodigoInvalido},
		{"evento com limiar", map[string]any{"regra": map[string]any{"regra_id": "NOVA", "nome": "x", "tipo": "EVENTO",
			"metrica": "m", "limiar": 1, "severidade": "INFO"}}, mensagens.CodigoInvalido},
		{"id com minúsculas", map[string]any{"regra": comID(limiar, "nova")}, mensagens.CodigoInvalido},
		{"id diferente do caminho", map[string]any{"id": "A", "regra": comID(limiar, "B"), "versao_esperada": 0}, mensagens.CodigoInvalido},
		{"severidade inválida", map[string]any{"regra": map[string]any{"regra_id": "NOVA", "nome": "x", "tipo": "EVENTO",
			"metrica": "m", "severidade": "GRAVE"}}, mensagens.CodigoInvalido},
	}
	for _, k := range casos {
		if r := c.comando(t, "regras.gravar", k.params); r.Sucesso || r.Codigo != k.codigo {
			t.Errorf("%s: %+v, esperava %s", k.nome, r, k.codigo)
		}
	}
	if r := c.comando(t, "regras.gravar", map[string]any{"regra": comID(limiar, "NOVA_REGRA")}); !r.Sucesso {
		t.Fatalf("regra nova: %+v", r)
	}
	r := c.comando(t, "regras.listar", map[string]any{})
	var lista []acessobd.RegraAlerta
	json.Unmarshal(r.Dados, &lista)
	if !r.Sucesso || len(lista) != 8 {
		t.Errorf("listar: %d regras", len(lista))
	}
}

func comID(m map[string]any, id string) map[string]any {
	out := map[string]any{"regra_id": id}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func TestAlertaCarregadoNaoSeRepeteDepoisDeReiniciar(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.conflito(t, "CAIS03")
	// Reinício: uns alertas novos com o mesmo C9.
	depois := NovosAlertas(c.bd, c.pub, c.rel, logMudo(), metricas.Novo())
	if err := depois.Carregar(context.Background()); err != nil {
		t.Fatal(err)
	}
	depois.Tratar(context.Background(), kafka.Mensagem{Topico: mensagens.TopicoAlocacoes, Envelope: envelope(t, mensagens.TipoEventoAlocacaoMsg,
		mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocConflito, EspacoID: "CAIS03", OcorridoEm: t0})})
	if len(c.bd.alertas) != 1 {
		t.Fatalf("%d alertas gravados depois do reinício", len(c.bd.alertas))
	}
}

func TestAlertaFalhaAPublicarRepeteSemDuplicar(t *testing.T) {
	c := novoCenarioAlertas(t)
	c.pub.falhar = 1
	msg := mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocConflito, EspacoID: "CAIS03", OcorridoEm: t0}
	if err := c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, msg); err == nil {
		t.Fatal("a falha do produtor tem de voltar ao consumidor")
	}
	if err := c.receber(t, mensagens.TopicoAlocacoes, mensagens.TipoEventoAlocacaoMsg, msg); err != nil { // a reentrega
		t.Fatal(err)
	}
	if len(c.bd.alertas) != 1 || len(c.pub.alertas) != 1 {
		t.Fatalf("gravados %d, publicados %d; esperava 1 e 1", len(c.bd.alertas), len(c.pub.alertas))
	}
}

func TestAlertaMensagemIlegivelESaltada(t *testing.T) {
	c := novoCenarioAlertas(t)
	err := c.al.Tratar(context.Background(), kafka.Mensagem{Topico: mensagens.TopicoAlocacoes,
		Envelope: envelope(t, mensagens.TipoAlerta, map[string]string{})})
	if err == nil || !errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("erro %v, esperava ErrDescartar", err)
	}
}
