package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// grupoComandos é o grupo de consumidores dos comandos do Gestor no C6.
const grupoComandos = "c6-gestao-indicadores"

// prefixoComandos: o C6 trata indicadores.* (T31, T32 e T34 acrescentam regras.*, alertas.* e exportacao.*).
const prefixoComandos = "indicadores."

// Comandos trata os comandos do Gestor dirigidos ao C6.
type Comandos struct {
	bd  AcessoDados
	log *slog.Logger
}

func (c *Comandos) tratadores() map[string]gestor.TratadorComando {
	return map[string]gestor.TratadorComando{
		"indicadores.listar_anomalias": c.listarAnomalias,
	}
}

// listarAnomalias: filtros opcionais fonte_id, motivo, desde, ate, limite (≤ 500, omissão 100), mais recentes
// primeiro. Os filtros são validados aqui, para o Gestor receber uma mensagem clara; o C9 volta a validá-los.
func (c *Comandos) listarAnomalias(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p acessobd.ListarAnomaliasParams
	if len(cmd.Parametros) > 0 {
		if err := json.Unmarshal(cmd.Parametros, &p); err != nil {
			return gestor.Erro(mensagens.CodigoInvalido, "parâmetros inválidos: "+err.Error())
		}
	}
	if msg := validarFiltros(&p); msg != "" {
		return gestor.Erro(mensagens.CodigoInvalido, msg)
	}
	var lista []acessobd.AnomaliaRegistada
	if err := c.bd.Executar(ctx, "indicadores.listar_anomalias", "anomalias", p, &lista); err != nil {
		return respostaDeErroBD(err, c.log)
	}
	if lista == nil {
		lista = []acessobd.AnomaliaRegistada{}
	}
	return gestor.Ok(lista)
}

// validarFiltros normaliza o limite e devolve a mensagem de erro, ou "" se os filtros são aceitáveis.
func validarFiltros(p *acessobd.ListarAnomaliasParams) string {
	switch {
	case p.Limite == 0:
		p.Limite = acessobd.LimiteAnomaliasOmissao
	case p.Limite < 0 || p.Limite > acessobd.LimiteAnomaliasMaximo:
		return "limite tem de estar entre 1 e 500"
	}
	if p.Motivo != nil && !mensagens.MotivoAnomalia(*p.Motivo).Valido() {
		return "motivo desconhecido: " + *p.Motivo
	}
	if p.Desde != nil && p.Ate != nil && p.Ate.Before(*p.Desde) {
		return "ate é anterior a desde"
	}
	if p.FonteID != nil && *p.FonteID == "" {
		p.FonteID = nil
	}
	return ""
}

// respostaDeErroBD traduz um erro do C9 para o Gestor.
func respostaDeErroBD(err error, log *slog.Logger) mensagens.RespostaGestor {
	switch {
	case errors.Is(err, acessobd.ErrInvalido):
		return gestor.Erro(mensagens.CodigoInvalido, err.Error())
	case errors.Is(err, acessobd.ErrNaoEncontrado):
		return gestor.Erro(mensagens.CodigoNaoEncontrado, err.Error())
	case errors.Is(err, acessobd.ErrTimeout):
		log.Warn("acesso a dados sem resposta a tempo", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "o acesso a dados não respondeu a tempo")
	default:
		log.Error("acesso a dados falhou", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "erro no acesso a dados")
	}
}
