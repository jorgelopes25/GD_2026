package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// grupoComandos é o grupo de consumidores dos comandos do Gestor no C6.
const grupoComandos = "c6-gestao-indicadores"

// prefixosComandos: o C6 trata indicadores.*, regras.*, alertas.* e exportacao.*.
var prefixosComandos = []string{"indicadores.", "regras.", "alertas.", "exportacao."}

// Comandos trata os comandos do Gestor dirigidos ao C6.
type Comandos struct {
	bd         AcessoDados
	alertas    *Alertas
	exportador *Exportador
	log        *slog.Logger
}

func (c *Comandos) tratadores() map[string]gestor.TratadorComando {
	return map[string]gestor.TratadorComando{
		"indicadores.listar_anomalias": c.listarAnomalias,
		"regras.listar":                c.listarRegras,
		"regras.gravar":                c.gravarRegra,
		"alertas.reconhecer":           c.reconhecerAlerta,
		"exportacao.criar":             c.exportador.criar,
		"exportacao.registar_descarga": c.exportador.registarDescarga,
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
	case errors.Is(err, acessobd.ErrConflito):
		return gestor.Erro(mensagens.CodigoConflito, err.Error())
	case errors.Is(err, acessobd.ErrTimeout):
		log.Warn("acesso a dados sem resposta a tempo", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "o acesso a dados não respondeu a tempo")
	default:
		log.Error("acesso a dados falhou", "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "erro no acesso a dados")
	}
}

// listarRegras devolve as regras na última versão (do C9: é a fonte de verdade).
func (c *Comandos) listarRegras(ctx context.Context, _ mensagens.ComandoGestor) mensagens.RespostaGestor {
	var regras []acessobd.RegraAlerta
	if err := c.bd.Executar(ctx, "indicadores.listar_regras", chaveBDAlertas, struct{}{}, &regras); err != nil {
		return respostaDeErroBD(err, c.log)
	}
	if regras == nil {
		regras = []acessobd.RegraAlerta{}
	}
	return gestor.Ok(regras)
}

// regraEditada é a regra como o Gestor a envia: sem versão nem autoria; ativa por omissão. versao_esperada pode
// vir aqui ou ao lado da regra (o C0 põe o corpo do pedido em "regra").
type regraEditada struct {
	RegraID        string   `json:"regra_id"`
	Nome           string   `json:"nome"`
	Tipo           string   `json:"tipo"`
	Metrica        string   `json:"metrica"`
	Ambito         *string  `json:"ambito"`
	Operador       *string  `json:"operador"`
	Limiar         *float64 `json:"limiar"`
	DuracaoS       int      `json:"duracao_s"`
	Severidade     string   `json:"severidade"`
	Ativa          *bool    `json:"ativa"`
	VersaoEsperada *int     `json:"versao_esperada"`
}

// pedidoGravarRegra: POST /api/regras manda {regra}; PUT /api/regras/{id} manda {id, regra}.
type pedidoGravarRegra struct {
	ID             string        `json:"id"`
	Regra          *regraEditada `json:"regra"`
	VersaoEsperada *int          `json:"versao_esperada"`
}

// gravarRegra grava a versão seguinte (nunca altera as anteriores). Uma regra nova tem versao_esperada 0 (ou
// nenhuma); editar uma regra existente exige a versão vista, para não apagar uma edição de outra pessoa.
func (c *Comandos) gravarRegra(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p pedidoGravarRegra
	if err := json.Unmarshal(cmd.Parametros, &p); err != nil || p.Regra == nil {
		return gestor.Erro(mensagens.CodigoInvalido, "parâmetros inválidos: falta a regra")
	}
	r := p.Regra
	if p.ID != "" {
		if r.RegraID != "" && r.RegraID != p.ID {
			return gestor.Erro(mensagens.CodigoInvalido, "regra_id diferente do identificador do caminho")
		}
		r.RegraID = p.ID
	}
	versao := p.VersaoEsperada
	if versao == nil {
		versao = r.VersaoEsperada
	}
	if versao == nil {
		if p.ID != "" {
			return gestor.Erro(mensagens.CodigoInvalido, "versao_esperada em falta: indica a versão que estás a editar")
		}
		versao = new(int)
	}
	regra := acessobd.RegraAlerta{RegraID: r.RegraID, Nome: strings.TrimSpace(r.Nome), Tipo: r.Tipo, Metrica: r.Metrica,
		Ambito: r.Ambito, Operador: r.Operador, Limiar: r.Limiar, DuracaoS: r.DuracaoS,
		Severidade: mensagens.Severidade(r.Severidade), Ativa: r.Ativa == nil || *r.Ativa}
	if regra.Ambito != nil && *regra.Ambito == "" {
		regra.Ambito = nil
	}
	if msg := validarRegra(regra, *versao); msg != "" {
		return gestor.Erro(mensagens.CodigoInvalido, msg)
	}
	gravada, err := c.alertas.GravarRegra(ctx, acessobd.GravarRegraParams{Regra: regra, VersaoEsperada: *versao,
		Utilizador: cmd.Utilizador, Agora: c.alertas.rel.Agora()})
	if errors.Is(err, acessobd.ErrConflito) {
		return gestor.Erro(mensagens.CodigoConflito, fmt.Sprintf("a regra %s já não está na versão %d: volta a lê-la", regra.RegraID, *versao))
	}
	if err != nil {
		return respostaDeErroBD(err, c.log)
	}
	return gestor.Ok(gravada)
}

// validarRegra devolve a mensagem de erro para o Gestor, ou "". O C9 volta a validar.
func validarRegra(r acessobd.RegraAlerta, versao int) string {
	switch {
	case !regraIDValido(r.RegraID):
		return "regra_id tem de ter 1 a 64 caracteres A-Z, 0-9 ou _"
	case r.Nome == "" || utf8.RuneCountInString(r.Nome) > 100:
		return "nome tem de ter 1 a 100 caracteres"
	case r.Metrica == "" || len(r.Metrica) > 100:
		return "metrica tem de ter 1 a 100 caracteres"
	case r.Ambito != nil && len(*r.Ambito) > 80:
		return "ambito tem no máximo 80 caracteres"
	case !r.Severidade.Valido():
		return "severidade tem de ser INFO, AVISO ou CRITICO"
	case r.DuracaoS < 0 || r.DuracaoS > 86400:
		return "duracao_s tem de estar entre 0 e 86400"
	case versao < 0:
		return "versao_esperada não pode ser negativa"
	}
	switch r.Tipo {
	case acessobd.RegraLimiar:
		if r.Operador == nil || !operadorValido(*r.Operador) {
			return "uma regra LIMIAR precisa de operador (>, >=, <, <= ou =)"
		}
		if r.Limiar == nil || math.IsNaN(*r.Limiar) || math.IsInf(*r.Limiar, 0) || math.Abs(*r.Limiar) >= 1e10 {
			return "uma regra LIMIAR precisa de um limiar numérico"
		}
	case acessobd.RegraEvento:
		if r.Operador != nil || r.Limiar != nil {
			return "uma regra EVENTO não tem operador nem limiar"
		}
	default:
		return "tipo tem de ser LIMIAR ou EVENTO"
	}
	return ""
}

func operadorValido(op string) bool {
	switch op {
	case ">", ">=", "<", "<=", "=":
		return true
	}
	return false
}

func regraIDValido(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// reconhecerAlerta: {alerta_id}. ATIVO → RECONHECIDO; reconhecer outra vez (ou um alerta resolvido) é CONFLITO.
func (c *Comandos) reconhecerAlerta(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		AlertaID string `json:"alerta_id"`
	}
	if err := json.Unmarshal(cmd.Parametros, &p); err != nil || p.AlertaID == "" || len(p.AlertaID) > 64 {
		return gestor.Erro(mensagens.CodigoInvalido, "alerta_id em falta ou inválido")
	}
	al, err := c.alertas.Reconhecer(ctx, p.AlertaID, cmd.Utilizador)
	if errors.Is(err, acessobd.ErrConflito) {
		return gestor.Erro(mensagens.CodigoConflito, "o alerta "+p.AlertaID+" já não está ATIVO")
	}
	if err != nil {
		return respostaDeErroBD(err, c.log)
	}
	return gestor.Ok(al)
}
