package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const (
	grupoComandos   = "c7-simulacao"
	prefixoComandos = "simulacao."
)

// sufixoVersao: a versão N de um cenário tem o identificador da primeira com "-vN".
var sufixoVersao = regexp.MustCompile(`-v[0-9]+$`)

// Comandos trata os comandos simulacao.* do Gestor.
type Comandos struct {
	servico    context.Context // o do serviço, para as execuções em segundo plano
	repo       Repositorio
	executor   *Executor
	fotografar func(ctx context.Context) (Fotografia, Posicoes, error)
	rel        relogio.Relogio
	log        *slog.Logger
}

func (c *Comandos) tratadores() map[string]gestor.TratadorComando {
	return map[string]gestor.TratadorComando{
		"simulacao.criar_referencia": c.criarReferencia,
		"simulacao.criar_cenario":    c.criarCenario,
		"simulacao.executar":         c.executar,
		"simulacao.listar":           c.listar,
		"simulacao.obter":            c.obter,
		"simulacao.comparar":         c.comparar,
	}
}

// lerParams lê os parâmetros de um comando.
func lerParams(cmd mensagens.ComandoGestor, destino any) error {
	if len(cmd.Parametros) == 0 {
		return nil
	}
	if err := json.Unmarshal(cmd.Parametros, destino); err != nil {
		return fmt.Errorf("parâmetros inválidos: %w", err)
	}
	return nil
}

func invalido(msg string) mensagens.RespostaGestor { return gestor.Erro(mensagens.CodigoInvalido, msg) }

func validarNome(nome string) (string, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" || utf8.RuneCountInString(nome) > 100 {
		return "", errors.New("nome tem de ter 1 a 100 caracteres")
	}
	return nome, nil
}

// erroRepo traduz um erro do repositório. oque diz ao Gestor o que se procurava.
func (c *Comandos) erroRepo(err error, oque string) mensagens.RespostaGestor {
	switch {
	case errors.Is(err, errNaoEncontrado):
		return gestor.Erro(mensagens.CodigoNaoEncontrado, oque+" não existe")
	case errors.Is(err, errConflito):
		return gestor.Erro(mensagens.CodigoConflito, oque+" mudou entretanto: volta a tentar")
	}
	c.log.Error("base de dados de simulação falhou", "erro", err)
	return gestor.Erro(mensagens.CodigoErroInterno, "erro na base de dados de simulação")
}

// criarReferencia: {nome}. Lê os tópicos até ao fim e guarda a fotografia com as posições lidas.
func (c *Comandos) criarReferencia(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		Nome string `json:"nome"`
	}
	if err := lerParams(cmd, &p); err != nil {
		return invalido(err.Error())
	}
	nome, err := validarNome(p.Nome)
	if err != nil {
		return invalido(err.Error())
	}
	foto, posicoes, err := c.fotografar(ctx)
	if err != nil {
		c.log.Error("fotografia do terminal falhou", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "não foi possível fotografar o terminal")
	}
	ref := Referencia{ReferenciaID: mensagens.NovoID(foto.Instante), Nome: nome, CriadaEm: foto.Instante, Fotografia: foto, Posicoes: posicoes}
	if err := c.repo.GravarReferencia(ctx, ref); err != nil {
		return c.erroRepo(err, "a referência")
	}
	cais, ocupados := 0, 0
	for _, e := range foto.Espacos {
		if e.Tipo == mensagens.EspacoCais {
			cais++
			if foto.Estados[e.EspacoID] == mensagens.EspacoOcupado {
				ocupados++
			}
		}
	}
	c.log.Info("referência criada", "referencia_id", ref.ReferenciaID, "cais", cais, "cais_ocupados", ocupados, "escalas", len(foto.Escalas))
	return gestor.Ok(map[string]any{"referencia_id": ref.ReferenciaID, "nome": nome, "criada_em": ref.CriadaEm,
		"cais": cais, "cais_ocupados": ocupados, "escalas": len(foto.Escalas)})
}

// criarCenario: {nome, referencia_id, semente, parametros, cenario_anterior?}. Um cenário não se altera depois de
// criado; com cenario_anterior, cria-se a versão seguinte, e as anteriores ficam com os seus resultados.
func (c *Comandos) criarCenario(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		Nome            string          `json:"nome"`
		ReferenciaID    string          `json:"referencia_id"`
		Semente         *int64          `json:"semente"`
		Parametros      json.RawMessage `json:"parametros"`
		CenarioAnterior string          `json:"cenario_anterior"`
	}
	if err := lerParams(cmd, &p); err != nil {
		return invalido(err.Error())
	}
	nome, err := validarNome(p.Nome)
	if err != nil {
		return invalido(err.Error())
	}
	if p.ReferenciaID == "" {
		return invalido("falta referencia_id: cria primeiro uma referência")
	}
	if p.Semente == nil {
		return invalido("falta a semente: sem ela a simulação não se podia repetir")
	}
	ref, err := c.repo.ObterReferencia(ctx, p.ReferenciaID)
	if err != nil {
		return c.erroRepo(err, "a referência "+p.ReferenciaID)
	}
	params, err := LerParametros(p.Parametros, ref.Fotografia)
	if err != nil {
		return invalido(err.Error())
	}
	agora := c.rel.Agora()
	cen := Cenario{CenarioID: mensagens.NovoID(agora), Nome: nome, Versao: 1, ReferenciaID: p.ReferenciaID, Semente: *p.Semente,
		Parametros: params, Estado: estadoCriado, CriadoPor: cmd.Utilizador, CriadoEm: agora}
	if p.CenarioAnterior != "" {
		anterior, err := c.repo.ObterCenario(ctx, p.CenarioAnterior)
		if err != nil {
			return c.erroRepo(err, "o cenário "+p.CenarioAnterior)
		}
		base := sufixoVersao.ReplaceAllString(anterior.CenarioID, "")
		ultima, err := c.repo.UltimaVersao(ctx, base)
		if err != nil {
			return c.erroRepo(err, "o cenário "+base)
		}
		cen.Versao = ultima + 1
		cen.CenarioID = fmt.Sprintf("%s-v%d", base, cen.Versao)
	}
	if err := c.repo.GravarCenario(ctx, cen); err != nil {
		return c.erroRepo(err, "o cenário")
	}
	return gestor.Ok(cen)
}

// executar: {cenario_id}. Responde logo; o resultado chega por simulacao-resultados.
func (c *Comandos) executar(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	cen, resp := c.lerCenario(ctx, cmd)
	if resp != nil {
		return *resp
	}
	if err := c.repo.IniciarExecucao(ctx, cen.CenarioID); err != nil {
		if errors.Is(err, errConflito) {
			return gestor.Erro(mensagens.CodigoConflito, "o cenário "+cen.CenarioID+" já está em execução")
		}
		return c.erroRepo(err, "o cenário "+cen.CenarioID)
	}
	c.executor.Lancar(c.servico, cen)
	return gestor.Ok(map[string]string{"cenario_id": cen.CenarioID, "estado": estadoEmExecucao})
}

func (c *Comandos) lerCenario(ctx context.Context, cmd mensagens.ComandoGestor) (Cenario, *mensagens.RespostaGestor) {
	var p struct {
		CenarioID string `json:"cenario_id"`
	}
	falha := func(r mensagens.RespostaGestor) (Cenario, *mensagens.RespostaGestor) { return Cenario{}, &r }
	if err := lerParams(cmd, &p); err != nil {
		return falha(invalido(err.Error()))
	}
	if p.CenarioID == "" {
		return falha(invalido("falta cenario_id"))
	}
	cen, err := c.repo.ObterCenario(ctx, p.CenarioID)
	if err != nil {
		return falha(c.erroRepo(err, "o cenário "+p.CenarioID))
	}
	return cen, nil
}

// listar devolve {cenarios, referencias}, os mais recentes primeiro, cada cenário com o último resultado.
func (c *Comandos) listar(ctx context.Context, _ mensagens.ComandoGestor) mensagens.RespostaGestor {
	cenarios, err := c.repo.ListarCenarios(ctx, "")
	if err != nil {
		return c.erroRepo(err, "a lista")
	}
	refs, err := c.repo.ListarReferencias(ctx)
	if err != nil {
		return c.erroRepo(err, "a lista")
	}
	for i := range cenarios {
		if cenarios[i].Resultado != nil {
			cenarios[i].Resultado.Comparacao = comparacaoDe(cenarios[i], cenarios)
		}
	}
	return gestor.Ok(map[string]any{"cenarios": cenarios, "referencias": refs})
}

// obter: {cenario_id}.
func (c *Comandos) obter(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	cen, resp := c.lerCenario(ctx, cmd)
	if resp != nil {
		return *resp
	}
	if cen.Resultado != nil {
		outros, err := c.repo.ListarCenarios(ctx, cen.ReferenciaID)
		if err != nil {
			return c.erroRepo(err, "o cenário")
		}
		cen.Resultado.Comparacao = comparacaoDe(cen, outros)
	}
	return gestor.Ok(cen)
}

// comparar: {cenario_a, cenario_b}. As diferenças são de B em relação a A, no último resultado de cada um.
func (c *Comandos) comparar(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		A string `json:"cenario_a"`
		B string `json:"cenario_b"`
	}
	if err := lerParams(cmd, &p); err != nil {
		return invalido(err.Error())
	}
	if p.A == "" || p.B == "" {
		return invalido("faltam cenario_a e cenario_b")
	}
	var par [2]Cenario
	for i, id := range []string{p.A, p.B} {
		cen, err := c.repo.ObterCenario(ctx, id)
		if err != nil {
			return c.erroRepo(err, "o cenário "+id)
		}
		if cen.Resultado == nil {
			return gestor.Erro(mensagens.CodigoConflito, "o cenário "+id+" ainda não foi executado")
		}
		par[i] = cen
	}
	return gestor.Ok(map[string]any{"cenario_a": p.A, "cenario_b": p.B,
		"mesma_referencia": par[0].ReferenciaID == par[1].ReferenciaID,
		"metricas":         Comparar(par[0].Resultado.Metricas, par[1].Resultado.Metricas)})
}
