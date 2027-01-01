package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

var ctxT = context.Background()

// mudarEspaco entrega ao alocador um estado físico do espaço, alterado no instante atual do relógio.
func mudarEspaco(t *testing.T, a *Alocador, espaco string, estado mensagens.EstadoEspaco, quando time.Time) error {
	t.Helper()
	return a.ReagirEstado(ctxT, envelope(t, mensagens.TipoEstadoEspaco, mensagens.EstadoEspacoMsg{EspacoID: espaco,
		Estado: estado, SyncStatus: mensagens.SincSincronizado, AlteradoEm: quando}))
}

// atribuicaoDe devolve a atribuição em memória de um serviço num estado.
func atribuicaoDe(t *testing.T, a *Alocador, servico string, estado mensagens.EstadoAtribuicao) mensagens.Atribuicao {
	t.Helper()
	for _, at := range a.mem.EmVigor() {
		if at.ServicoID == servico && at.Estado == estado {
			return at
		}
	}
	t.Fatalf("%s sem atribuição %s em memória: %+v", servico, estado, a.mem.EmVigor())
	return mensagens.Atribuicao{}
}

// doServico devolve a atribuição original (sem substitui_id) de um serviço no C9 falso.
func (c *c9Falso) doServico(servico string) mensagens.Atribuicao {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range c.porID {
		if a.ServicoID == servico && a.SubstituiID == nil {
			return a
		}
	}
	return mensagens.Atribuicao{}
}

func (p *produtorFalso) ultimos(tipo mensagens.TipoEventoAlocacao) []publicacao {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []publicacao
	for _, f := range p.feitas {
		if f.evento.Tipo == tipo {
			out = append(out, f)
		}
	}
	return out
}

// doServicoTipo filtra as publicações de um tipo para um serviço.
func doServicoTipo(ps []publicacao, servico string) []publicacao {
	var out []publicacao
	for _, p := range ps {
		if p.evento.ServicoID == servico {
			out = append(out, p)
		}
	}
	return out
}

func comando(t *testing.T, nome, utilizador string, params any) mensagens.ComandoGestor {
	t.Helper()
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return mensagens.ComandoGestor{Comando: nome, Utilizador: utilizador, Parametros: b}
}

// demoAteConflito corre o cenário de demonstração até ao conflito do CAIS03: S010 chega (1 min), fica para além
// da partida (4 min) e, aos 7 min, a chegada de S011 (8 min) entra no horizonte de conflito de 2 min.
func demoAteConflito(t *testing.T) (*Alocador, *c9Falso, *produtorFalso) {
	t.Helper()
	mem, _ := cenarioDemo(t)
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	a.horizonteConflito = 2 * time.Minute
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	rel.Avancar(time.Minute)
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoOcupado, rel.Agora()); err != nil {
		t.Fatal(err)
	}
	rel.Avancar(4 * time.Minute) // 5 min: a reserva de S010 acabou, S011 ainda fora do horizonte
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if n := pub.contar(mensagens.EventoAlocConflito); n != 0 {
		t.Fatalf("aos 5 min já há %d conflitos", n)
	}
	s010 := c9.doServico("S010")
	if s010.Estado != mensagens.AtribuicaoTerminada || s010.Motivo != motivoFimComPresenca {
		t.Fatalf("S010 no C9: %s, motivo %q", s010.Estado, s010.Motivo)
	}
	if pub.contar(mensagens.EventoAlocTermino) != 1 {
		t.Fatal("sem TERMINO de S010")
	}
	rel.Avancar(2 * time.Minute) // 7 min
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	return a, c9, pub
}

// Acompanhamento: OCUPADO → EM_CURSO (INICIO); LIVRE → TERMINADA (TERMINO).
func TestAcompanhamento(t *testing.T) {
	mem, _ := cenarioDemo(t)
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	rel.Avancar(2 * time.Minute)
	if err := mudarEspaco(t, a, "CAIS01", mensagens.EspacoOcupado, rel.Agora()); err != nil {
		t.Fatal(err)
	}
	s020 := atribuicaoDe(t, a, "S020", mensagens.AtribuicaoEmCurso)
	if s020.OcupadoDesde == nil || !s020.OcupadoDesde.Equal(rel.Agora()) || c9.estado(s020.AtribuicaoID) != mensagens.AtribuicaoEmCurso {
		t.Fatalf("S020 em curso: %+v (C9 %s)", s020, c9.estado(s020.AtribuicaoID))
	}
	if n := pub.contar(mensagens.EventoAlocInicio); n != 1 {
		t.Fatalf("INICIO publicado %d vezes", n)
	}
	// O mesmo estado outra vez não é uma transição.
	if err := mudarEspaco(t, a, "CAIS01", mensagens.EspacoOcupado, rel.Agora()); err != nil {
		t.Fatal(err)
	}
	if n := pub.contar(mensagens.EventoAlocInicio); n != 1 {
		t.Fatalf("INICIO repetido: %d", n)
	}
	rel.Avancar(3 * time.Minute)
	if err := mudarEspaco(t, a, "CAIS01", mensagens.EspacoLivre, rel.Agora()); err != nil {
		t.Fatal(err)
	}
	if c9.estado(s020.AtribuicaoID) != mensagens.AtribuicaoTerminada || pub.contar(mensagens.EventoAlocTermino) != 1 {
		t.Fatalf("S020 depois de sair: %s, TERMINO %d", c9.estado(s020.AtribuicaoID), pub.contar(mensagens.EventoAlocTermino))
	}
	// Um estado mais antigo do que o aplicado é ignorado.
	if err := mudarEspaco(t, a, "CAIS01", mensagens.EspacoOcupado, rel.Agora().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := pub.contar(mensagens.EventoAlocInicio); n != 1 {
		t.Fatalf("estado antigo provocou INICIO: %d", n)
	}
}

// Se o C9 falhar, o estado não fica em memória e a mesma mensagem, repetida, volta a ser uma transição.
func TestAcompanhamentoFalhaC9Repete(t *testing.T) {
	mem, _ := cenarioDemo(t)
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	rel.Avancar(time.Minute)
	c9.falhar = acessobd.ErrTimeout
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoOcupado, rel.Agora()); err == nil {
		t.Fatal("a falha do C9 devia voltar ao consumidor")
	}
	if pub.contar(mensagens.EventoAlocInicio) != 0 {
		t.Fatal("publicou INICIO sem gravar")
	}
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoOcupado, rel.Agora()); err != nil {
		t.Fatal(err)
	}
	if pub.contar(mensagens.EventoAlocInicio) != 1 {
		t.Fatal("a repetição não iniciou a atribuição")
	}
	atribuicaoDe(t, a, "S010", mensagens.AtribuicaoEmCurso)
}

// Demo: conflito no CAIS03 aos 7 min → CONFLITO (uma vez) e proposta para o CAIS04; confirmar → S011 ATIVA no
// CAIS04 e a original REALOCADA; confirmar de novo → CONFLITO.
func TestRealocacaoConfirmada(t *testing.T) {
	a, c9, pub := demoAteConflito(t)
	conf := pub.ultimos(mensagens.EventoAlocConflito)
	if len(conf) != 1 || conf[0].evento.ServicoID != "S011" || conf[0].evento.EspacoID != "CAIS03" ||
		!strings.Contains(conf[0].evento.Descricao, "para além do previsto") {
		t.Fatalf("CONFLITO: %+v", conf)
	}
	props := pub.ultimos(mensagens.EventoAlocPropostaRealocacao)
	if len(props) != 1 || props[0].evento.Atribuicao.EspacoID != "CAIS04" {
		t.Fatalf("propostas: %+v", props)
	}
	prop := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta)
	original := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoAtiva)
	if prop.SubstituiID == nil || *prop.SubstituiID != original.AtribuicaoID || original.EspacoID != "CAIS03" {
		t.Fatalf("proposta %+v, original %+v", prop, original)
	}
	// Mais ciclos com o conflito: nem CONFLITO nem proposta repetidos.
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if pub.contar(mensagens.EventoAlocConflito) != 1 || pub.contar(mensagens.EventoAlocPropostaRealocacao) != 1 {
		t.Fatal("conflito ou proposta repetidos")
	}

	cmd := comando(t, "alocacao.confirmar_realocacao", "gestor", map[string]string{"atribuicao_id": prop.AtribuicaoID})
	r := a.confirmarRealocacao(ctxT, cmd)
	if !r.Sucesso {
		t.Fatalf("confirmar: %+v", r)
	}
	if c9.estado(prop.AtribuicaoID) != mensagens.AtribuicaoAtiva || c9.estado(original.AtribuicaoID) != mensagens.AtribuicaoRealocada {
		t.Fatalf("C9: proposta %s, original %s", c9.estado(prop.AtribuicaoID), c9.estado(original.AtribuicaoID))
	}
	ativa := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoAtiva)
	if ativa.EspacoID != "CAIS04" || ativa.DecididoPor != "gestor" {
		t.Fatalf("S011 em vigor: %+v", ativa)
	}
	if n := len(doServicoTipo(pub.ultimos(mensagens.EventoAlocDecisao), "S011")); n != 2 {
		t.Fatalf("DECISAO publicada %d vezes, queria 2", n)
	}
	if r := a.confirmarRealocacao(ctxT, cmd); r.Sucesso || r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("segunda confirmação: %+v", r)
	}
	// Depois de confirmada, o CAIS03 continua ocupado mas S011 já não tem nada lá: sem novos conflitos.
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if pub.contar(mensagens.EventoAlocConflito) != 1 || pub.contar(mensagens.EventoAlocPropostaRealocacao) != 1 {
		t.Fatal("conflito ou proposta depois da confirmação")
	}
	if got := pub.atribuidos(); got["S011"] != "CAIS03" || pub.contar(mensagens.EventoAlocAtribuicao) != len(pub.ultimos(mensagens.EventoAlocAtribuicao)) {
		t.Fatalf("o ciclo voltou a atribuir S011: %v", got)
	}
}

// Rejeitar → CANCELADA; a nova proposta não volta a sugerir o CAIS04 durante 10 minutos.
func TestRealocacaoRejeitada(t *testing.T) {
	a, c9, pub := demoAteConflito(t)
	prop := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta)
	r := a.rejeitarRealocacao(ctxT, comando(t, "alocacao.rejeitar_realocacao", "gestor", map[string]string{"atribuicao_id": prop.AtribuicaoID}))
	if !r.Sucesso {
		t.Fatalf("rejeitar: %+v", r)
	}
	if c9.estado(prop.AtribuicaoID) != mensagens.AtribuicaoCancelada {
		t.Fatalf("proposta no C9: %s", c9.estado(prop.AtribuicaoID))
	}
	var cancelada mensagens.Atribuicao
	if err := json.Unmarshal(r.Dados, &cancelada); err != nil || cancelada.DecididoPor != "gestor" || cancelada.Motivo != "rejeitada por gestor" {
		t.Fatalf("resposta: %+v (%v)", cancelada, err)
	}
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	props := pub.ultimos(mensagens.EventoAlocPropostaRealocacao)
	if len(props) != 2 || props[1].evento.Atribuicao.EspacoID == "CAIS04" || props[1].evento.Atribuicao.EspacoID == "CAIS03" {
		t.Fatalf("propostas depois da rejeição: %+v", props)
	}
	if pub.contar(mensagens.EventoAlocConflito) != 1 {
		t.Fatal("CONFLITO repetido depois da rejeição")
	}
	// Rejeitar outra vez a mesma proposta: CONFLITO.
	if r := a.rejeitarRealocacao(ctxT, comando(t, "alocacao.rejeitar_realocacao", "gestor", map[string]string{"atribuicao_id": prop.AtribuicaoID})); r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("segunda rejeição: %+v", r)
	}
}

// Se o cais original fica livre antes da decisão, a proposta é cancelada pelo sistema.
func TestPropostaCanceladaQuandoConflitoResolve(t *testing.T) {
	a, c9, pub := demoAteConflito(t)
	prop := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta)
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoLivre, a.rel.Agora()); err != nil {
		t.Fatal(err)
	}
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if c9.estado(prop.AtribuicaoID) != mensagens.AtribuicaoCancelada {
		t.Fatalf("proposta: %s", c9.estado(prop.AtribuicaoID))
	}
	dec := doServicoTipo(pub.ultimos(mensagens.EventoAlocDecisao), "S011")
	if len(dec) != 1 || dec[0].evento.Atribuicao.DecididoPor != decididoPorSistema {
		t.Fatalf("DECISAO: %+v", dec)
	}
	if atribuicaoDe(t, a, "S011", mensagens.AtribuicaoAtiva).EspacoID != "CAIS03" {
		t.Fatal("S011 devia continuar no CAIS03")
	}
	if r := a.confirmarRealocacao(ctxT, comando(t, "alocacao.confirmar_realocacao", "gestor", map[string]string{"atribuicao_id": prop.AtribuicaoID})); r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("confirmar proposta cancelada: %+v", r)
	}
}

// Parâmetros inválidos e erros do C9 nos comandos.
func TestComandosErros(t *testing.T) {
	a, c9, _ := demoAteConflito(t)
	prop := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta)
	if r := a.confirmarRealocacao(ctxT, mensagens.ComandoGestor{Comando: "alocacao.confirmar_realocacao", Utilizador: "gestor",
		Parametros: json.RawMessage(`{}`)}); r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("sem id: %+v", r)
	}
	if r := a.rejeitarRealocacao(ctxT, comando(t, "alocacao.rejeitar_realocacao", "gestor",
		map[string]string{"atribuicao_id": prop.AtribuicaoID, "motivo": strings.Repeat("x", 256)})); r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("motivo longo: %+v", r)
	}
	c9.falhar = acessobd.ErrTimeout
	if r := a.confirmarRealocacao(ctxT, comando(t, "alocacao.confirmar_realocacao", "gestor",
		map[string]string{"atribuicao_id": prop.AtribuicaoID})); r.Codigo != mensagens.CodigoErroInterno {
		t.Fatalf("C9 em baixo: %+v", r)
	}
	if atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta).AtribuicaoID != prop.AtribuicaoID {
		t.Fatal("a proposta devia continuar aberta")
	}
	if r := a.listar(ctxT, mensagens.ComandoGestor{Comando: "alocacao.listar", Utilizador: "gestor",
		Parametros: json.RawMessage(`{"estados":["XPTO"]}`)}); r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("estado desconhecido: %+v", r)
	}
	if r := a.listar(ctxT, mensagens.ComandoGestor{Comando: "alocacao.listar", Utilizador: "gestor"}); !r.Sucesso {
		t.Fatalf("listar: %+v", r)
	}
}

// Uma atribuição ATIVA cujo fim passou sem a viatura chegar é cancelada (SEM_CHEGADA); uma escala nova para o
// mesmo serviço volta a receber cais.
func TestCancelarSemChegada(t *testing.T) {
	mem, _ := cenarioDemo(t)
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	s020 := c9.doServico("S020")
	rel.Avancar(6*time.Minute + time.Second) // S020 (2–6 min) nunca chegou ao CAIS01
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	depois := c9.porID[s020.AtribuicaoID]
	if depois.Estado != mensagens.AtribuicaoCancelada || depois.Motivo != motivoSemChegada || depois.DecididoPor != decididoPorSistema {
		t.Fatalf("S020: %+v", depois)
	}
	if len(doServicoTipo(pub.ultimos(mensagens.EventoAlocDecisao), "S020")) != 1 {
		t.Fatal("sem DECISAO de S020")
	}
	nova := mensagens.Escala{ServicoID: "S020", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 11.5,
		ChegadaPrevista: rel.Agora().Add(5 * time.Minute), PartidaPrevista: rel.Agora().Add(9 * time.Minute), RecebidaEm: rel.Agora()}
	if err := mem.AplicarEscala(nova); err != nil {
		t.Fatal(err)
	}
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if at := atribuicaoDe(t, a, "S020", mensagens.AtribuicaoAtiva); !at.InicioPrevisto.Equal(nova.ChegadaPrevista) {
		t.Fatalf("nova atribuição de S020: %+v", at)
	}
}
