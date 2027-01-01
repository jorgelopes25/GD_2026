package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// grupoComandos é o grupo de consumidores dos comandos do Gestor no C4. É diferente do grupo das escalas: um grupo
// por consumidor, para que os rebalanceamentos de um não mexam no outro.
const grupoComandos = "c4-alocacao-comandos"

// prefixoComandos: o C4 trata alocacao.*.
const prefixoComandos = "alocacao."

// maxMotivoRejeicao é o tamanho máximo do motivo de rejeição (coluna motivo, VARCHAR(255)).
const maxMotivoRejeicao = 255

// tratadores devolve os comandos do Gestor que o C4 trata.
func (a *Alocador) tratadores() map[string]gestor.TratadorComando {
	return map[string]gestor.TratadorComando{
		"alocacao.confirmar_realocacao": a.confirmarRealocacao,
		"alocacao.rejeitar_realocacao":  a.rejeitarRealocacao,
		"alocacao.listar":               a.listar,
	}
}

// lerProposta lê {atribuicao_id} e devolve a proposta em memória. Uma proposta que já não está PROPOSTA (decidida,
// cancelada ou desconhecida) é CONFLITO: outra decisão chegou primeiro.
func (a *Alocador) lerProposta(cmd mensagens.ComandoGestor, destino any, id func() string) (mensagens.Atribuicao, *mensagens.RespostaGestor) {
	if err := json.Unmarshal(cmd.Parametros, destino); err != nil || id() == "" {
		r := gestor.Erro(mensagens.CodigoInvalido, "parâmetros: atribuicao_id")
		return mensagens.Atribuicao{}, &r
	}
	if cmd.Utilizador == "" || len(cmd.Utilizador) > 64 {
		r := gestor.Erro(mensagens.CodigoInvalido, "utilizador em falta ou demasiado longo")
		return mensagens.Atribuicao{}, &r
	}
	p, ok := a.mem.Atribuicao(id())
	if !ok || p.Estado != mensagens.AtribuicaoProposta || p.SubstituiID == nil {
		r := gestor.Erro(mensagens.CodigoConflito, "a proposta "+id()+" já não está à espera de decisão")
		return mensagens.Atribuicao{}, &r
	}
	return p, nil
}

// confirmarRealocacao: a proposta passa a ATIVA (decidida pelo utilizador) e a original a REALOCADA, na mesma
// transação do C9 (RNF06). Publica DECISAO para as duas. Confirmar duas vezes: a segunda é CONFLITO.
func (a *Alocador) confirmarRealocacao(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	a.op.Lock()
	defer a.op.Unlock()
	var p struct {
		AtribuicaoID string `json:"atribuicao_id"`
	}
	prop, erro := a.lerProposta(cmd, &p, func() string { return p.AtribuicaoID })
	if erro != nil {
		return *erro
	}
	agora := a.rel.Agora()
	var r acessobd.RealocacaoConfirmada
	if err := a.bd.Executar(ctx, "alocacao.confirmar_realocacao", chaveBD, acessobd.ConfirmarRealocacaoParams{
		PropostaID: prop.AtribuicaoID, OriginalID: *prop.SubstituiID, Utilizador: cmd.Utilizador, Agora: agora}, &r); err != nil {
		return a.respostaDeErroBD(err)
	}
	a.mem.GuardarAtribuicao(r.Proposta)
	a.mem.GuardarAtribuicao(r.Original)
	a.mem.EsquecerConflito(r.Original.AtribuicaoID)
	a.log.Info("realocação confirmada", "servico", r.Proposta.ServicoID, "de", r.Original.EspacoID, "para", r.Proposta.EspacoID,
		"utilizador", cmd.Utilizador)
	descricao := fmt.Sprintf("%s passa do %s para o %s (confirmado por %s)", r.Proposta.ServicoID, r.Original.EspacoID,
		r.Proposta.EspacoID, cmd.Utilizador)
	// A decisão já está gravada: uma falha a publicar fica para o próximo ciclo e não muda a resposta.
	if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocDecisao, r.Proposta, descricao, agora); err != nil {
		a.log.Warn("decisão por publicar", "erro", err)
	}
	if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocDecisao, r.Original, descricao, agora); err != nil {
		a.log.Warn("decisão por publicar", "erro", err)
	}
	a.sinalizarDepois(ctx)
	return gestor.Ok(r)
}

// rejeitarRealocacao: a proposta passa a CANCELADA (decidida pelo utilizador); o cais proposto não volta a ser
// sugerido para a mesma atribuição durante 10 minutos. O ciclo seguinte procura outro.
func (a *Alocador) rejeitarRealocacao(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	a.op.Lock()
	defer a.op.Unlock()
	var p struct {
		AtribuicaoID string  `json:"atribuicao_id"`
		Motivo       *string `json:"motivo"`
	}
	prop, erro := a.lerProposta(cmd, &p, func() string { return p.AtribuicaoID })
	if erro != nil {
		return *erro
	}
	motivo := "rejeitada por " + cmd.Utilizador
	if p.Motivo != nil && strings.TrimSpace(*p.Motivo) != "" {
		motivo = strings.TrimSpace(*p.Motivo)
	}
	if utf8.RuneCountInString(motivo) > maxMotivoRejeicao {
		return gestor.Erro(mensagens.CodigoInvalido, "o motivo tem mais de 255 caracteres")
	}
	agora := a.rel.Agora()
	depois, err := a.mudarEstado(ctx, acessobd.AtualizarAtribuicaoParams{AtribuicaoID: prop.AtribuicaoID,
		Estado: mensagens.AtribuicaoCancelada, EstadoEsperado: mensagens.AtribuicaoProposta, Motivo: &motivo,
		DecididoPor: &cmd.Utilizador, DecididoEm: &agora, Agora: agora})
	if err != nil {
		return a.respostaDeErroBD(err)
	}
	a.mem.Rejeitar(*prop.SubstituiID, prop.EspacoID, agora)
	a.log.Info("realocação rejeitada", "servico", depois.ServicoID, "cais", depois.EspacoID, "utilizador", cmd.Utilizador)
	if err := a.publicarAtribuicao(ctx, mensagens.EventoAlocDecisao, depois,
		fmt.Sprintf("proposta de %s para o %s rejeitada por %s", depois.ServicoID, depois.EspacoID, cmd.Utilizador), agora); err != nil {
		a.log.Warn("decisão por publicar", "erro", err)
	}
	a.sinalizarDepois(ctx)
	return gestor.Ok(depois)
}

// listar devolve as atribuições nos estados pedidos (omissão: as em vigor), lidas do C9. Serve para depuração.
func (a *Alocador) listar(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p acessobd.ListarAtribuicoesParams
	if len(cmd.Parametros) > 0 {
		if err := json.Unmarshal(cmd.Parametros, &p); err != nil {
			return gestor.Erro(mensagens.CodigoInvalido, "parâmetros: estados (lista)")
		}
	}
	if len(p.Estados) == 0 {
		p.Estados = []mensagens.EstadoAtribuicao{mensagens.AtribuicaoProposta, mensagens.AtribuicaoAtiva, mensagens.AtribuicaoEmCurso}
	}
	for _, e := range p.Estados {
		if !e.Valido() {
			return gestor.Erro(mensagens.CodigoInvalido, "estado desconhecido: "+string(e))
		}
	}
	var lista []mensagens.Atribuicao
	if err := a.bd.Executar(ctx, "alocacao.listar_atribuicoes", chaveBD, p, &lista); err != nil {
		return a.respostaDeErroBD(err)
	}
	if lista == nil {
		lista = []mensagens.Atribuicao{}
	}
	return gestor.Ok(lista)
}

// respostaDeErroBD traduz um erro do C9 para o Gestor.
func (a *Alocador) respostaDeErroBD(err error) mensagens.RespostaGestor {
	switch {
	case errors.Is(err, acessobd.ErrConflito):
		return gestor.Erro(mensagens.CodigoConflito, "a decisão já não é possível: o estado mudou entretanto")
	case errors.Is(err, acessobd.ErrNaoEncontrado):
		return gestor.Erro(mensagens.CodigoNaoEncontrado, err.Error())
	case errors.Is(err, acessobd.ErrInvalido):
		return gestor.Erro(mensagens.CodigoInvalido, err.Error())
	case errors.Is(err, acessobd.ErrTimeout):
		a.log.Warn("acesso a dados sem resposta a tempo", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "o acesso a dados não respondeu a tempo")
	default:
		a.log.Error("acesso a dados falhou", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "erro no acesso a dados")
	}
}
