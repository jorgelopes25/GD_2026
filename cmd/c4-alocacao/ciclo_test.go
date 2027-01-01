package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var t0 = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

// c9Falso guarda as escalas e as atribuições e faz as mudanças de estado com verificação, como o C9.
// falhar faz falhar a próxima operação de escrita de atribuições.
type c9Falso struct {
	mu          sync.Mutex
	escalas     []mensagens.Escala
	atribuicoes []mensagens.Atribuicao // gravadas, pela ordem
	porID       map[string]mensagens.Atribuicao
	falhar      error

	comandos map[string]*acessobd.ComandoSinalizacao // comando_id → comando (T28)
}

func devolver(resultado, v any) error {
	if resultado == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, resultado)
}

func (c *c9Falso) Executar(_ context.Context, operacao, chave string, params, resultado any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if chave == "" {
		return fmt.Errorf("%w: chave de ordenação vazia", acessobd.ErrInvalido)
	}
	if c.porID == nil {
		c.porID = map[string]mensagens.Atribuicao{}
	}
	if operacao != "alocacao.gravar_escala" && c.falhar != nil {
		err := c.falhar
		c.falhar = nil
		return err
	}
	switch operacao {
	case "alocacao.gravar_escala":
		c.escalas = append(c.escalas, params.(mensagens.Escala))
	case "alocacao.gravar_atribuicao":
		a := params.(mensagens.Atribuicao)
		if _, existe := c.porID[a.AtribuicaoID]; existe {
			return acessobd.ErrDuplicado
		}
		c.atribuicoes = append(c.atribuicoes, a)
		c.porID[a.AtribuicaoID] = a
	case "alocacao.atualizar_atribuicao":
		p := params.(acessobd.AtualizarAtribuicaoParams)
		a, ok := c.porID[p.AtribuicaoID]
		if !ok {
			return acessobd.ErrNaoEncontrado
		}
		if a.Estado != p.EstadoEsperado {
			return acessobd.ErrConflito
		}
		a.Estado = p.Estado
		if p.OcupadoDesde != nil {
			a.OcupadoDesde = p.OcupadoDesde
		}
		if p.Motivo != nil {
			a.Motivo = *p.Motivo
		}
		if p.DecididoPor != nil {
			a.DecididoPor = *p.DecididoPor
		}
		if p.DecididoEm != nil {
			a.DecididoEm = *p.DecididoEm
		}
		c.porID[a.AtribuicaoID] = a
		return devolver(resultado, a)
	case "alocacao.confirmar_realocacao":
		p := params.(acessobd.ConfirmarRealocacaoParams)
		prop, orig := c.porID[p.PropostaID], c.porID[p.OriginalID]
		if prop.Estado != mensagens.AtribuicaoProposta || orig.Estado != mensagens.AtribuicaoAtiva {
			return acessobd.ErrConflito
		}
		prop.Estado, prop.DecididoPor, prop.DecididoEm = mensagens.AtribuicaoAtiva, p.Utilizador, p.Agora
		orig.Estado = mensagens.AtribuicaoRealocada
		c.porID[prop.AtribuicaoID], c.porID[orig.AtribuicaoID] = prop, orig
		return devolver(resultado, acessobd.RealocacaoConfirmada{Proposta: prop, Original: orig})
	case "alocacao.listar_atribuicoes":
		var out []mensagens.Atribuicao
		for _, a := range c.porID {
			out = append(out, a)
		}
		return devolver(resultado, out)
	case "alocacao.gravar_comando_sinalizacao", "alocacao.marcar_comando_publicado", "alocacao.marcar_comando_expirado",
		"alocacao.listar_comandos_pendentes", "alocacao.listar_ultimos_comandos", "alocacao.atualizar_comando":
		return c.sinalizacao(operacao, params, resultado)
	default:
		return fmt.Errorf("%w: operação inesperada %s", acessobd.ErrInvalido, operacao)
	}
	return nil
}

// estado devolve o estado atual de uma atribuição no C9 falso.
func (c *c9Falso) estado(id string) mensagens.EstadoAtribuicao {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.porID[id].Estado
}

type publicacao struct {
	chave  string
	evento mensagens.EventoAlocacao
}

type produtorFalso struct {
	mu     sync.Mutex
	feitas []publicacao
	falhar error

	comandos       []mensagens.ComandoAtuacao // publicados em comandos-atuacao
	falharComandos error
}

func (p *produtorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if topico == mensagens.TopicoComandosAtuacao && tipo == mensagens.TipoComandoAtuacao {
		if p.falharComandos != nil {
			return mensagens.Envelope{}, p.falharComandos
		}
		c := payload.(mensagens.ComandoAtuacao)
		if err := c.Validar(); err != nil || chave != c.AtuadorID {
			return mensagens.Envelope{}, fmt.Errorf("comando inválido (%v) ou chave %q errada", err, chave)
		}
		p.comandos = append(p.comandos, c)
		return mensagens.Envelope{}, nil
	}
	if topico != mensagens.TopicoAlocacoes || tipo != mensagens.TipoEventoAlocacaoMsg {
		return mensagens.Envelope{}, fmt.Errorf("publicação inesperada em %s (%s)", topico, tipo)
	}
	if p.falhar != nil {
		return mensagens.Envelope{}, p.falhar
	}
	ev := payload.(mensagens.EventoAlocacao)
	if err := ev.Validar(); err != nil {
		return mensagens.Envelope{}, fmt.Errorf("evento inválido: %w", err)
	}
	p.feitas = append(p.feitas, publicacao{chave, ev})
	return mensagens.Envelope{}, nil
}

// atribuidos devolve servico → espaço das publicações ATRIBUICAO.
func (p *produtorFalso) atribuidos() map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]string{}
	for _, f := range p.feitas {
		if f.evento.Tipo == mensagens.EventoAlocAtribuicao {
			out[f.evento.ServicoID] = f.evento.Atribuicao.EspacoID
		}
	}
	return out
}

func (p *produtorFalso) contar(tipo mensagens.TipoEventoAlocacao) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, f := range p.feitas {
		if f.evento.Tipo == tipo {
			n++
		}
	}
	return n
}

func envelope(t *testing.T, tipo string, payload any) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "teste", "t", payload, t0)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func elemento(t *testing.T, e mensagens.Espaco, versao int) mensagens.Envelope {
	t.Helper()
	dados := fmt.Appendf(nil, `{"espaco_id":%q,"tipo":%q,"designacao":"x","zona":"NORTE","capacidade":1,"comprimento_max_m":%v,"tipos_viatura":%s,"estado_operacional":%q}`,
		e.EspacoID, e.Tipo, comprimento(e.ComprimentoMaxM), tiposJSON(e.TiposViatura), e.EstadoOperacional)
	return envelope(t, mensagens.TipoElementoConfiguracao, mensagens.ElementoConfiguracao{
		Tipo: mensagens.ElementoEspaco, ID: e.EspacoID, Versao: versao, Dados: dados})
}

func comprimento(c *float64) string {
	if c == nil {
		return "null"
	}
	return fmt.Sprint(*c)
}

func tiposJSON(ts []mensagens.TipoViatura) string {
	s := "["
	for i, t := range ts {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf("%q", t)
	}
	return s + "]"
}

// cenarioDemo monta a memória com a topologia de referência, a ocupação inicial e a escala de cenarios/demo.json
// (instantes relativos a t0).
func cenarioDemo(t *testing.T) (*Memoria, dadosref.Topologia) {
	t.Helper()
	topo, err := dadosref.LerTopologia("../../dados/topologia_referencia.json")
	if err != nil {
		t.Fatal(err)
	}
	cen, err := dadosref.LerCenario("../../cenarios/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	m := NovaMemoria()
	for _, e := range topo.Espacos {
		if err := m.AplicarConfiguracao(elemento(t, e, 1)); err != nil {
			t.Fatal(err)
		}
	}
	var estados []mensagens.EstadoEspacoMsg
	for id, estado := range cen.OcupacaoInicial {
		estados = append(estados, mensagens.EstadoEspacoMsg{EspacoID: id, Estado: mensagens.EstadoEspaco(estado)})
	}
	m.CarregarEstados(estados)
	for _, s := range cen.Servicos {
		preferido := s.EspacoPreferido
		if err := m.AplicarEscala(mensagens.Escala{ServicoID: s.ServicoID, TipoViatura: s.TipoViatura, ComprimentoM: s.ComprimentoM,
			EspacoPreferido: &preferido, ChegadaPrevista: t0.Add(time.Duration(s.ChegadaOffset)),
			PartidaPrevista: t0.Add(time.Duration(s.PartidaOffset)), RecebidaEm: t0}); err != nil {
			t.Fatal(err)
		}
	}
	return m, topo
}

func alocadorTeste(mem *Memoria, horizonte time.Duration) (*Alocador, *c9Falso, *produtorFalso, *relogio.Falso) {
	c9, pub, rel := &c9Falso{}, &produtorFalso{}, relogio.NovoFalso(t0)
	return NovoAlocador(mem, c9, pub, rel, slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo(), horizonte), c9, pub, rel
}

// Cenário de demonstração: S010 e S011 ficam os dois no CAIS03 (o atraso de S010 não está na escala); cada
// serviço fica no preferido; nada é atribuído duas vezes.
func TestCicloDemo(t *testing.T) {
	mem, _ := cenarioDemo(t)
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := pub.atribuidos()
	quer := map[string]string{"S010": "CAIS03", "S011": "CAIS03", "S020": "CAIS01", "S021": "CAIS02", "S024": "CAIS09",
		"S023": "CAIS06", "S028": "CAIS10", "S025": "CAIS11", "S026": "CAIS08"}
	for s, e := range quer {
		if got[s] != e {
			t.Errorf("%s → %q, queria %q", s, got[s], e)
		}
	}
	if len(got) != len(quer) {
		t.Errorf("atribuídos %v; queria só os que chegam nos primeiros 10 min", got)
	}
	if len(c9.atribuicoes) != len(quer) {
		t.Errorf("gravadas %d atribuições, queria %d", len(c9.atribuicoes), len(quer))
	}
	for _, f := range pub.feitas {
		at := f.evento.Atribuicao
		if f.chave != at.EspacoID || at.Estado != mensagens.AtribuicaoAtiva || at.DecididoPor != "SISTEMA" || at.Motivo != "preferido" {
			t.Errorf("publicação: chave %q, %+v", f.chave, *at)
		}
	}

	// Segundo ciclo: nada de novo.
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := pub.contar(mensagens.EventoAlocAtribuicao); n != len(quer) {
		t.Fatalf("depois do segundo ciclo há %d atribuições publicadas, queria %d", n, len(quer))
	}

	// Cinco minutos depois entram S027 (11 min) e S029 (12 min).
	rel.Avancar(5 * time.Minute)
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got = pub.atribuidos()
	if got["S027"] != "CAIS12" || got["S029"] != "CAIS01" {
		t.Fatalf("S027 → %q, S029 → %q", got["S027"], got["S029"])
	}
}

// RNF09: um cais fechado deixa de receber atribuições logo no ciclo seguinte.
func TestCaisFechadoNaoRecebe(t *testing.T) {
	mem, topo := cenarioDemo(t)
	for _, e := range topo.Espacos {
		if e.EspacoID == "CAIS03" {
			e.EstadoOperacional = mensagens.OperacionalFechado
			if err := mem.AplicarConfiguracao(elemento(t, e, 2)); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, _, pub, _ := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := pub.atribuidos()
	if got["S010"] == "CAIS03" || got["S010"] == "" || got["S011"] == "CAIS03" || got["S011"] == "" {
		t.Fatalf("com o CAIS03 fechado: S010 → %q, S011 → %q", got["S010"], got["S011"])
	}
}

// SEM_ESPACO sai uma vez por serviço; volta a sair se a escala mudar.
func TestSemEspacoUmaVez(t *testing.T) {
	mem, _ := cenarioDemo(t)
	enorme := mensagens.Escala{ServicoID: "S099", TipoViatura: mensagens.ViaturaArticulado, ComprimentoM: 40,
		ChegadaPrevista: t0.Add(5 * time.Minute), PartidaPrevista: t0.Add(15 * time.Minute), RecebidaEm: t0}
	if err := mem.AplicarEscala(enorme); err != nil {
		t.Fatal(err)
	}
	a, _, pub, _ := alocadorTeste(mem, 10*time.Minute)
	for range 3 {
		if err := a.Ciclo(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := pub.contar(mensagens.EventoAlocSemEspaco); n != 1 {
		t.Fatalf("SEM_ESPACO publicado %d vezes, queria 1", n)
	}
	enorme.ComprimentoM = 39
	if err := mem.AplicarEscala(enorme); err != nil {
		t.Fatal(err)
	}
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := pub.contar(mensagens.EventoAlocSemEspaco); n != 2 {
		t.Fatalf("depois de a escala mudar, SEM_ESPACO publicado %d vezes, queria 2", n)
	}
}

// Uma gravação que falha não publica nem fica em memória; o ciclo seguinte tenta de novo.
func TestFalhaAGravarTentaNoCicloSeguinte(t *testing.T) {
	mem := NovaMemoria()
	c := 15.0
	if err := mem.AplicarConfiguracao(elemento(t, mensagens.Espaco{EspacoID: "CAIS01", Tipo: mensagens.EspacoCais, ComprimentoMaxM: &c,
		TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano}, EstadoOperacional: mensagens.OperacionalAtivo}, 1)); err != nil {
		t.Fatal(err)
	}
	if err := mem.AplicarEscala(mensagens.Escala{ServicoID: "S1", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		ChegadaPrevista: t0.Add(5 * time.Minute), PartidaPrevista: t0.Add(15 * time.Minute), RecebidaEm: t0}); err != nil {
		t.Fatal(err)
	}
	a, c9, pub, _ := alocadorTeste(mem, 10*time.Minute)
	c9.falhar = acessobd.ErrTimeout
	if err := a.Ciclo(context.Background()); err == nil {
		t.Fatal("o ciclo devia devolver o erro da gravação")
	}
	if len(pub.feitas) != 0 {
		t.Fatalf("publicou sem gravar: %+v", pub.feitas)
	}
	if len(c9.atribuicoes) != 0 {
		t.Fatalf("gravou apesar da falha: %+v", c9.atribuicoes)
	}
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := pub.atribuidos(); got["S1"] != "CAIS01" || len(c9.atribuicoes) != 1 {
		t.Fatalf("segundo ciclo: %v, gravadas %d", got, len(c9.atribuicoes))
	}
}

// Uma publicação que falha é repetida no ciclo seguinte, sem gravar outra atribuição.
func TestFalhaAPublicarRepete(t *testing.T) {
	mem, _ := cenarioDemo(t)
	a, c9, pub, _ := alocadorTeste(mem, 2*time.Minute) // só S010 (1 min) e S020 (2 min)
	pub.falhar = errors.New("kafka em baixo")
	if err := a.Ciclo(context.Background()); err == nil {
		t.Fatal("o ciclo devia devolver o erro da publicação")
	}
	pub.falhar = nil
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := pub.atribuidos()
	if len(c9.atribuicoes) != 2 || got["S010"] != "CAIS03" || got["S020"] != "CAIS01" || len(pub.feitas) != 2 {
		t.Fatalf("gravadas %d, publicadas %v", len(c9.atribuicoes), got)
	}
}

// As atribuições em vigor lidas no arranque contam como reservas; as já terminadas não ficam em memória.
func TestAtribuicoesDoArranqueContam(t *testing.T) {
	mem, _ := cenarioDemo(t)
	mem.GuardarAtribuicao(mensagens.Atribuicao{AtribuicaoID: "X", ServicoID: "S999", EspacoID: "CAIS03",
		InicioPrevisto: t0, FimPrevisto: t0.Add(30 * time.Minute), Estado: mensagens.AtribuicaoAtiva, DecididoPor: "SISTEMA", DecididoEm: t0})
	mem.GuardarAtribuicao(mensagens.Atribuicao{AtribuicaoID: "Y", ServicoID: "S998", EspacoID: "CAIS01",
		InicioPrevisto: t0, FimPrevisto: t0.Add(30 * time.Minute), Estado: mensagens.AtribuicaoTerminada, DecididoPor: "SISTEMA", DecididoEm: t0})
	a, _, pub, _ := alocadorTeste(mem, 10*time.Minute)
	if err := a.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := pub.atribuidos()
	if got["S010"] == "CAIS03" || got["S020"] != "CAIS01" {
		t.Fatalf("S010 → %q (o CAIS03 está reservado), S020 → %q (a reserva do CAIS01 terminou)", got["S010"], got["S020"])
	}
}

// A escala é gravada no C9 antes de entrar em memória; uma escala inválida é descartada.
func TestTratarEscala(t *testing.T) {
	mem := NovaMemoria()
	c9 := &c9Falso{}
	boa := mensagens.Escala{ServicoID: "S1", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		ChegadaPrevista: t0, PartidaPrevista: t0.Add(time.Minute), RecebidaEm: t0}
	if err := tratarEscala(context.Background(), c9, mem, envelope(t, mensagens.TipoEscala, boa)); err != nil {
		t.Fatal(err)
	}
	if len(c9.escalas) != 1 {
		t.Fatalf("escalas gravadas: %d", len(c9.escalas))
	}
	if _, n, _ := mem.Resumo(); n != 1 {
		t.Fatalf("escalas em memória: %d", n)
	}
	ma := boa
	ma.PartidaPrevista = ma.ChegadaPrevista
	if err := tratarEscala(context.Background(), c9, mem, envelope(t, mensagens.TipoEscala, ma)); !errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("escala inválida: %v", err)
	}
}
