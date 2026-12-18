package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const referencia = "../../dados/topologia_referencia.json"

// armazemFalso guarda a topologia em memória, com versões, como o C9 faria.
type armazemFalso struct {
	mu          sync.Mutex
	tc          acessobd.TopologiaCompleta
	atribuicoes map[string]int
	ocupados    map[string]int
	gravados    []string
	removidos   []string
}

func (a *armazemFalso) Listar(context.Context) (acessobd.TopologiaCompleta, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tc, nil
}

func (a *armazemFalso) EstaVazia(context.Context) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.tc.Espacos) == 0, nil
}

func (a *armazemFalso) AtribuicoesAtivas(_ context.Context, espaco string) (int, error) {
	return a.atribuicoes[espaco], nil
}

func (a *armazemFalso) OcupadosParque(_ context.Context, parque string) (int, error) {
	return a.ocupados[parque], nil
}

// Gravar aplica as regras do C9: criar exige ID novo; editar exige a versão atual.
func (a *armazemFalso) Gravar(_ context.Context, tipo mensagens.TipoElemento, elemento any, versaoEsperada int) (json.RawMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, _ := json.Marshal(elemento)
	var campos map[string]any
	json.Unmarshal(b, &campos)
	id := ""
	for _, c := range []string{"espaco_id", "fonte_id", "atuador_id", "parque_id"} {
		if v, ok := campos[c].(string); ok {
			id = v
		}
	}
	a.gravados = append(a.gravados, string(tipo)+":"+id)
	switch tipo {
	case mensagens.ElementoEspaco:
		e := elemento.(acessobd.EspacoTopologia)
		for i := range a.tc.Espacos {
			if a.tc.Espacos[i].EspacoID == id {
				if versaoEsperada == 0 {
					return nil, acessobd.ErrDuplicado
				}
				if a.tc.Espacos[i].Versao != versaoEsperada {
					return nil, acessobd.ErrConflito
				}
				e.Versao = versaoEsperada + 1
				a.tc.Espacos[i] = e
				return json.Marshal(e)
			}
		}
		e.Versao = 1
		a.tc.Espacos = append(a.tc.Espacos, e)
		return json.Marshal(e)
	case mensagens.ElementoFonte:
		f := elemento.(acessobd.FonteTopologia)
		for i := range a.tc.Fontes {
			if a.tc.Fontes[i].FonteID == id {
				if a.tc.Fontes[i].Versao != versaoEsperada {
					return nil, acessobd.ErrConflito
				}
				f.Versao = versaoEsperada + 1
				a.tc.Fontes[i] = f
				return json.Marshal(f)
			}
		}
		f.Versao = 1
		a.tc.Fontes = append(a.tc.Fontes, f)
		return json.Marshal(f)
	case mensagens.ElementoParque:
		p := elemento.(acessobd.ParqueTopologia)
		if a.tc.Parque != nil && a.tc.Parque.Versao != versaoEsperada && versaoEsperada != 0 {
			return nil, acessobd.ErrConflito
		}
		p.Versao = 1
		if a.tc.Parque != nil {
			p.Versao = a.tc.Parque.Versao + 1
		}
		a.tc.Parque = &p
		return json.Marshal(p)
	}
	f := elemento.(acessobd.AtuadorTopologia)
	f.Versao = 1
	a.tc.Atuadores = append(a.tc.Atuadores, f)
	return json.Marshal(f)
}

func (a *armazemFalso) Remover(_ context.Context, tipo mensagens.TipoElemento, id string, versaoEsperada int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.removidos = append(a.removidos, string(tipo)+":"+id)
	if tipo == mensagens.ElementoEspaco {
		for i, e := range a.tc.Espacos {
			if e.EspacoID == id {
				if e.Versao != versaoEsperada {
					return acessobd.ErrConflito
				}
				a.tc.Espacos = append(a.tc.Espacos[:i], a.tc.Espacos[i+1:]...)
				return nil
			}
		}
	}
	if tipo == mensagens.ElementoFonte {
		for i, f := range a.tc.Fontes {
			if f.FonteID == id {
				if f.Versao != versaoEsperada {
					return acessobd.ErrConflito
				}
				a.tc.Fontes = append(a.tc.Fontes[:i], a.tc.Fontes[i+1:]...)
				return nil
			}
		}
	}
	return acessobd.ErrNaoEncontrado
}

// publicadorFalso guarda os elementos publicados em configuracao.
type publicadorFalso struct {
	mu         sync.Mutex
	publicados []mensagens.ElementoConfiguracao
}

func (p *publicadorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if topico != mensagens.TopicoConfiguracao || tipo != mensagens.TipoElementoConfiguracao {
		return mensagens.Envelope{}, errors.New("tópico ou tipo inesperado")
	}
	p.publicados = append(p.publicados, payload.(mensagens.ElementoConfiguracao))
	return mensagens.Envelope{}, nil
}

func (p *publicadorFalso) lista() []mensagens.ElementoConfiguracao {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]mensagens.ElementoConfiguracao(nil), p.publicados...)
}

// topologiaDeTeste carrega a referência e dá-lhe versão 1 a tudo, como depois do arranque.
func topologiaDeTeste(t *testing.T) acessobd.TopologiaCompleta {
	t.Helper()
	ref, err := dadosref.LerTopologia(referencia)
	if err != nil {
		t.Fatal(err)
	}
	tc := acessobd.TopologiaCompleta{Parque: &acessobd.ParqueTopologia{ParqueID: ref.Parque.ParqueID,
		Designacao: ref.Parque.Designacao, CapacidadeViaturas: ref.Parque.CapacidadeViaturas, Versao: 1}}
	for _, e := range ref.Espacos {
		x := espacoDaBase(e)
		x.Versao = 1
		tc.Espacos = append(tc.Espacos, x)
	}
	for _, f := range ref.Fontes {
		x := fonteDaBase(f)
		x.Versao = 1
		tc.Fontes = append(tc.Fontes, x)
	}
	for _, a := range ref.Atuadores {
		x := atuadorDaBase(a)
		x.Versao = 1
		tc.Atuadores = append(tc.Atuadores, x)
	}
	return tc
}

func novoComandosDeTeste(t *testing.T, arm *armazemFalso) (*Comandos, *publicadorFalso) {
	t.Helper()
	pub := &publicadorFalso{}
	c := &Comandos{arm: arm, pub: pub, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return c, pub
}

func comando(nome string, params any) mensagens.ComandoGestor {
	b, _ := json.Marshal(params)
	return mensagens.ComandoGestor{Comando: nome, Utilizador: "gestor-1", Parametros: b}
}

func executar(t *testing.T, c *Comandos, nome string, params any) mensagens.RespostaGestor {
	t.Helper()
	h, ok := c.tratadores()[nome]
	if !ok {
		t.Fatalf("comando %s sem tratador", nome)
	}
	return h(context.Background(), comando(nome, params))
}

func espacoJSON(t *testing.T, e acessobd.EspacoTopologia) json.RawMessage {
	t.Helper()
	b, _ := json.Marshal(e)
	return b
}

func TestGravarEspacoNovoPublicaVersaoUm(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, pub := novoComandosDeTeste(t, arm)
	novo := espacoDaBase(espacoParaMensagem(acessobd.EspacoTopologia{EspacoID: "CAIS-NOVO", Tipo: mensagens.EspacoCais,
		Designacao: "Novo", Zona: "NORTE", Capacidade: 1, TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano},
		EstadoOperacional: mensagens.OperacionalAtivo}))
	r := executar(t, c, "topologia.gravar_espaco", map[string]any{"elemento": novo, "versao_esperada": 0})
	if !r.Sucesso {
		t.Fatalf("resposta = %+v", r)
	}
	pubs := pub.lista()
	if len(pubs) != 1 || pubs[0].ID != "CAIS-NOVO" || pubs[0].Versao != 1 || pubs[0].Tipo != mensagens.ElementoEspaco {
		t.Fatalf("publicado = %+v", pubs)
	}
}

func TestEditarEspacoPublicaVersaoSeguinte(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, pub := novoComandosDeTeste(t, arm)
	e := arm.tc.Espacos[0]
	e.Designacao = "Editado"
	r := executar(t, c, "topologia.gravar_espaco", map[string]any{"elemento": espacoJSON(t, e), "versao_esperada": 1})
	if !r.Sucesso {
		t.Fatalf("resposta = %+v", r)
	}
	if p := pub.lista(); len(p) != 1 || p[0].Versao != 2 {
		t.Fatalf("publicado = %+v; esperado versão 2", p)
	}
}

func TestVersaoDesatualizadaEConflitoENadaPublicado(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, pub := novoComandosDeTeste(t, arm)
	e := arm.tc.Espacos[0]
	r := executar(t, c, "topologia.gravar_espaco", map[string]any{"elemento": espacoJSON(t, e), "versao_esperada": 7})
	if r.Sucesso || r.Codigo != mensagens.CodigoConflito || r.Erro != msgConflito {
		t.Fatalf("resposta = %+v; esperado CONFLITO com a mensagem de concorrência", r)
	}
	if len(pub.lista()) != 0 {
		t.Fatal("com conflito, nada pode ser publicado")
	}
}

func TestTopologiaInvalidaNaoGravaNada(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, pub := novoComandosDeTeste(t, arm)
	fonte := acessobd.FonteTopologia{FonteID: "SENSOR-X", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "NAO-EXISTE", Ativa: true}
	r := executar(t, c, "topologia.gravar_fonte", map[string]any{"elemento": fonte, "versao_esperada": 0})
	if r.Sucesso || r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("resposta = %+v; esperado INVALIDO", r)
	}
	if len(arm.gravados) != 0 || len(pub.lista()) != 0 {
		t.Fatalf("gravou %v e publicou %v; nada devia acontecer", arm.gravados, pub.lista())
	}
}

func TestFecharEspacoComAtribuicaoAtivaEConflito(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t), atribuicoes: map[string]int{"CAIS04": 1}}
	c, pub := novoComandosDeTeste(t, arm)
	e := arm.tc.Espacos[0]
	for i := range arm.tc.Espacos {
		if arm.tc.Espacos[i].EspacoID == "CAIS04" {
			e = arm.tc.Espacos[i]
		}
	}
	e.EstadoOperacional = mensagens.OperacionalFechado
	r := executar(t, c, "topologia.gravar_espaco", map[string]any{"elemento": espacoJSON(t, e), "versao_esperada": 1})
	if r.Codigo != mensagens.CodigoConflito || !strings.Contains(r.Erro, "1 atribuições") {
		t.Fatalf("resposta = %+v", r)
	}
	if len(arm.gravados) != 0 || len(pub.lista()) != 0 {
		t.Fatal("com conflito de atribuição, nada pode ser gravado nem publicado")
	}
}

func TestRemoverEspacoComAtribuicaoAtivaEConflito(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t), atribuicoes: map[string]int{"LUG031": 2}}
	c, pub := novoComandosDeTeste(t, arm)
	// Um espaço sem fontes nem atuadores, só com atribuições.
	arm.tc.Fontes = nil
	arm.tc.Atuadores = nil
	r := executar(t, c, "topologia.remover", map[string]any{"tipo": "ESPACO", "id": "LUG031", "versao_esperada": 1})
	if r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("resposta = %+v; esperado CONFLITO", r)
	}
	if len(arm.removidos) != 0 || len(pub.lista()) != 0 {
		t.Fatal("com atribuições ativas, nada pode ser removido nem publicado")
	}
}

func TestRemoverEspacoSemLigacoesPublicaRemocao(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	arm.tc.Fontes = nil
	arm.tc.Atuadores = nil
	c, pub := novoComandosDeTeste(t, arm)
	r := executar(t, c, "topologia.remover", map[string]any{"tipo": "ESPACO", "id": "LUG040", "versao_esperada": 1})
	if !r.Sucesso {
		t.Fatalf("resposta = %+v", r)
	}
	p := pub.lista()
	if len(p) != 1 || !p[0].Removido || p[0].Versao != 2 || p[0].ID != "LUG040" {
		t.Fatalf("publicado = %+v; esperado remoção com versão 2", p)
	}
}

func TestRemoverElementoInexistenteENaoEncontrado(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, _ := novoComandosDeTeste(t, arm)
	r := executar(t, c, "topologia.remover", map[string]any{"tipo": "FONTE", "id": "NAO-EXISTE", "versao_esperada": 1})
	if r.Codigo != mensagens.CodigoNaoEncontrado {
		t.Fatalf("resposta = %+v", r)
	}
}

func TestCapacidadeDoParqueNaoBaixaAbaixoDosOcupados(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t), ocupados: map[string]int{"CCTB": 40}}
	c, pub := novoComandosDeTeste(t, arm)
	p := *arm.tc.Parque
	p.CapacidadeViaturas = 10
	r := executar(t, c, "topologia.gravar_parque", map[string]any{"elemento": p, "versao_esperada": 1})
	if r.Codigo != mensagens.CodigoConflito {
		t.Fatalf("resposta = %+v; esperado CONFLITO (capacidade 10 com 40 ocupados)", r)
	}
	if len(pub.lista()) != 0 {
		t.Fatal("nada publicado com conflito")
	}
}

func TestListarDevolveATopologia(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, _ := novoComandosDeTeste(t, arm)
	r := executar(t, c, "topologia.listar", map[string]any{})
	if !r.Sucesso {
		t.Fatalf("resposta = %+v", r)
	}
	var tc acessobd.TopologiaCompleta
	json.Unmarshal(r.Dados, &tc)
	if len(tc.Espacos) != 54 {
		t.Fatalf("espaços = %d; esperado 54", len(tc.Espacos))
	}
}

func TestComandoSemElementoOuComCamposMalFormadosEInvalido(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, _ := novoComandosDeTeste(t, arm)
	h := c.tratadores()["topologia.gravar_espaco"]
	r := h(context.Background(), mensagens.ComandoGestor{Comando: "topologia.gravar_espaco", Utilizador: "u", Parametros: json.RawMessage(`{"versao_esperada":0}`)})
	if r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("sem elemento: %+v", r)
	}
	r = executar(t, c, "topologia.gravar_espaco", map[string]any{"elemento": map[string]any{"designacao": "sem id"}, "versao_esperada": 0})
	if r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("sem identificador: %+v", r)
	}
}

func TestOTratadorDoGestorUsaOsMesmosNomes(t *testing.T) {
	arm := &armazemFalso{tc: topologiaDeTeste(t)}
	c, _ := novoComandosDeTeste(t, arm)
	for _, nome := range []string{"topologia.listar", "topologia.gravar_espaco", "topologia.gravar_fonte", "topologia.gravar_atuador", "topologia.gravar_parque", "topologia.remover"} {
		if _, ok := c.tratadores()[nome]; !ok {
			t.Errorf("falta o tratador %s", nome)
		}
	}
	var _ gestor.TratadorComando = c.listar
}
