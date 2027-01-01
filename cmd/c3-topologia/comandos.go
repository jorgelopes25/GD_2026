package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/topologia"
)

// msgConflito é a mensagem de CONFLITO quando a versão que quem grava viu já não é a atual.
const msgConflito = "a configuração foi alterada por outra pessoa"

// Comandos trata os comandos topologia.* do Gestor: valida na topologia completa, grava pelo C9 e publica
// em configuracao. Nesta ordem: se a validação ou a gravação falham, nada é publicado.
type Comandos struct {
	arm Armazem
	pub Publicador
	log *slog.Logger
}

// tratadores devolve a tabela de comandos que este serviço trata (prefixo topologia.).
func (c *Comandos) tratadores() map[string]gestor.TratadorComando {
	return map[string]gestor.TratadorComando{
		"topologia.listar":         c.listar,
		"topologia.gravar_espaco":  c.gravar(mensagens.ElementoEspaco),
		"topologia.gravar_fonte":   c.gravar(mensagens.ElementoFonte),
		"topologia.gravar_atuador": c.gravar(mensagens.ElementoAtuador),
		"topologia.gravar_parque":  c.gravar(mensagens.ElementoParque),
		"topologia.remover":        c.remover,
	}
}

func (c *Comandos) listar(ctx context.Context, _ mensagens.ComandoGestor) mensagens.RespostaGestor {
	tc, err := c.arm.Listar(ctx)
	if err != nil {
		return respostaDeErro(c.log, err, msgConflito)
	}
	return gestor.Ok(tc)
}

// paramsGravar é o corpo de topologia.gravar_*: o elemento e a versão que quem grava viu (0 = criar).
type paramsGravar struct {
	Elemento       json.RawMessage `json:"elemento"`
	VersaoEsperada int             `json:"versao_esperada"`
}

// gravar devolve o tratador de um tipo de elemento.
func (c *Comandos) gravar(tipo mensagens.TipoElemento) gestor.TratadorComando {
	return func(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
		var p paramsGravar
		if err := json.Unmarshal(cmd.Parametros, &p); err != nil || len(p.Elemento) == 0 {
			return gestor.Erro(mensagens.CodigoInvalido, "parâmetros: elemento e versao_esperada")
		}
		if p.VersaoEsperada < 0 {
			return gestor.Erro(mensagens.CodigoInvalido, "versao_esperada não pode ser negativa")
		}
		// Cada tipo: descodifica, valida na topologia completa e só depois grava.
		var elemento any
		var id string
		var erro *mensagens.RespostaGestor
		switch tipo {
		case mensagens.ElementoEspaco:
			var e acessobd.EspacoTopologia
			id, erro = lerElemento(p.Elemento, &e, func(x *acessobd.EspacoTopologia) string { return x.EspacoID })
			elemento = e
			if erro == nil {
				erro = c.validarEspaco(ctx, e)
			}
		case mensagens.ElementoFonte:
			var f acessobd.FonteTopologia
			id, erro = lerElemento(p.Elemento, &f, func(x *acessobd.FonteTopologia) string { return x.FonteID })
			elemento = f
			if erro == nil {
				erro = c.validarFonte(ctx, f)
			}
		case mensagens.ElementoAtuador:
			var a acessobd.AtuadorTopologia
			id, erro = lerElemento(p.Elemento, &a, func(x *acessobd.AtuadorTopologia) string { return x.AtuadorID })
			elemento = a
			if erro == nil {
				erro = c.validarAtuador(ctx, a)
			}
		case mensagens.ElementoParque:
			var pq acessobd.ParqueTopologia
			id, erro = lerElemento(p.Elemento, &pq, func(x *acessobd.ParqueTopologia) string { return x.ParqueID })
			elemento = pq
			if erro == nil {
				erro = c.validarParque(ctx, pq)
			}
		}
		if erro != nil {
			return *erro
		}

		gravado, err := c.arm.Gravar(ctx, tipo, elemento, p.VersaoEsperada)
		if err != nil {
			return respostaDeErro(c.log, err, msgConflito)
		}
		var versao struct {
			Versao int `json:"versao"`
		}
		if err := json.Unmarshal(gravado, &versao); err != nil || versao.Versao < 1 {
			c.log.Error("resposta de gravação sem versão", "tipo", tipo, "id", id)
			return gestor.Erro(mensagens.CodigoErroInterno, "erro interno")
		}
		if err := publicarElemento(ctx, c.pub, tipo, id, versao.Versao, elemento); err != nil {
			c.log.Error("configuração gravada mas não publicada", "tipo", tipo, "id", id, "erro", err)
			return gestor.Erro(mensagens.CodigoErroInterno, "gravado, mas a publicação falhou: tentar de novo")
		}
		return gestor.Ok(gravado)
	}
}

// lerElemento descodifica o elemento para destino e confere que tem identificador. Devolve o identificador.
// (ident é o campo de identificação já lido de destino; a chamada passa-o depois de o descodificar.)
func lerElemento[T any](bruto json.RawMessage, destino *T, ident func(*T) string) (string, *mensagens.RespostaGestor) {
	if err := json.Unmarshal(bruto, destino); err != nil {
		r := gestor.Erro(mensagens.CodigoInvalido, "elemento mal formado: "+err.Error())
		return "", &r
	}
	id := ident(destino)
	if id == "" {
		r := gestor.Erro(mensagens.CodigoInvalido, "o elemento não tem identificador")
		return "", &r
	}
	return id, nil
}

// topologiaAtual lê a topologia completa da base de dados e converte-a para a forma que a validação usa.
func (c *Comandos) topologiaAtual(ctx context.Context) (dadosref.Topologia, error) {
	tc, err := c.arm.Listar(ctx)
	if err != nil {
		return dadosref.Topologia{}, err
	}
	return paraDominio(tc), nil
}

// validarEspaco aplica a alteração a uma cópia da topologia, valida-a inteira e confere a alteração de estado.
func (c *Comandos) validarEspaco(ctx context.Context, e acessobd.EspacoTopologia) *mensagens.RespostaGestor {
	topo, err := c.topologiaAtual(ctx)
	if err != nil {
		return respostaPtr(respostaDeErro(c.log, err, msgConflito))
	}
	novo := espacoParaMensagem(e)
	nova, _ := topologia.Copiar(topo)
	nova.Espacos = substituirOuAcrescentar(nova.Espacos, novo, func(x mensagens.Espaco) string { return x.EspacoID }, novo.EspacoID)
	if err := topologia.ValidarTopologia(nova); err != nil {
		return respostaPtr(respostaDeValidacao(err))
	}
	for _, atual := range topo.Espacos {
		if atual.EspacoID == novo.EspacoID {
			n, err := c.arm.AtribuicoesAtivas(ctx, novo.EspacoID)
			if err != nil {
				return respostaPtr(respostaDeErro(c.log, err, msgConflito))
			}
			if err := topologia.ValidarAlteracaoEspaco(atual, novo, n); err != nil {
				return respostaPtr(respostaDeValidacao(err))
			}
		}
	}
	return nil
}

func (c *Comandos) validarFonte(ctx context.Context, f acessobd.FonteTopologia) *mensagens.RespostaGestor {
	topo, err := c.topologiaAtual(ctx)
	if err != nil {
		return respostaPtr(respostaDeErro(c.log, err, msgConflito))
	}
	nova, _ := topologia.Copiar(topo)
	nova.Fontes = substituirOuAcrescentar(nova.Fontes, fonteParaMensagem(f), func(x mensagens.Fonte) string { return x.FonteID }, f.FonteID)
	if err := topologia.ValidarTopologia(nova); err != nil {
		return respostaPtr(respostaDeValidacao(err))
	}
	return nil
}

func (c *Comandos) validarAtuador(ctx context.Context, a acessobd.AtuadorTopologia) *mensagens.RespostaGestor {
	topo, err := c.topologiaAtual(ctx)
	if err != nil {
		return respostaPtr(respostaDeErro(c.log, err, msgConflito))
	}
	nova, _ := topologia.Copiar(topo)
	nova.Atuadores = substituirOuAcrescentar(nova.Atuadores, atuadorParaMensagem(a), func(x mensagens.Atuador) string { return x.AtuadorID }, a.AtuadorID)
	if err := topologia.ValidarTopologia(nova); err != nil {
		return respostaPtr(respostaDeValidacao(err))
	}
	return nil
}

// validarParque: baixar a capacidade abaixo das viaturas ocupadas agora é CONFLITO.
func (c *Comandos) validarParque(ctx context.Context, p acessobd.ParqueTopologia) *mensagens.RespostaGestor {
	ocupados, err := c.arm.OcupadosParque(ctx, p.ParqueID)
	if err != nil {
		return respostaPtr(respostaDeErro(c.log, err, msgConflito))
	}
	if err := topologia.ValidarCapacidadeParque(p.CapacidadeViaturas, ocupados); err != nil {
		return respostaPtr(respostaDeValidacao(err))
	}
	return nil
}

// remover: topologia.remover com tipo, id e versão. Remover um espaço exige que não tenha ligações nem atribuições.
func (c *Comandos) remover(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor {
	var p struct {
		Tipo           mensagens.TipoElemento `json:"tipo"`
		ID             string                 `json:"id"`
		VersaoEsperada int                    `json:"versao_esperada"`
	}
	if err := json.Unmarshal(cmd.Parametros, &p); err != nil || p.ID == "" || p.VersaoEsperada < 1 {
		return gestor.Erro(mensagens.CodigoInvalido, "parâmetros: tipo, id e versao_esperada (≥ 1)")
	}
	topo, err := c.topologiaAtual(ctx)
	if err != nil {
		return respostaDeErro(c.log, err, msgConflito)
	}
	if !existe(topo, p.Tipo, p.ID) {
		return gestor.Erro(mensagens.CodigoNaoEncontrado, fmt.Sprintf("%s %s não existe", p.Tipo, p.ID))
	}
	if p.Tipo == mensagens.ElementoEspaco {
		n, err := c.arm.AtribuicoesAtivas(ctx, p.ID)
		if err != nil {
			return respostaDeErro(c.log, err, msgConflito)
		}
		if err := topologia.ValidarRemocaoEspaco(topo, p.ID, n); err != nil {
			return respostaDeValidacao(err)
		}
	}
	if err := c.arm.Remover(ctx, p.Tipo, p.ID, p.VersaoEsperada); err != nil {
		return respostaDeErro(c.log, err, "a configuração foi alterada por outra pessoa ou ainda tem ligações")
	}
	// A versão de uma remoção é a seguinte à que quem remove viu, para que os consumidores a apliquem.
	if err := publicarRemocao(ctx, c.pub, p.Tipo, p.ID, p.VersaoEsperada+1); err != nil {
		c.log.Error("remoção feita mas não publicada", "tipo", p.Tipo, "id", p.ID, "erro", err)
		return gestor.Erro(mensagens.CodigoErroInterno, "removido, mas a publicação falhou: tentar de novo")
	}
	return gestor.Ok(map[string]any{})
}

// existe diz se o elemento está na topologia.
func existe(t dadosref.Topologia, tipo mensagens.TipoElemento, id string) bool {
	switch tipo {
	case mensagens.ElementoEspaco:
		for _, e := range t.Espacos {
			if e.EspacoID == id {
				return true
			}
		}
	case mensagens.ElementoFonte:
		for _, f := range t.Fontes {
			if f.FonteID == id {
				return true
			}
		}
	case mensagens.ElementoAtuador:
		for _, a := range t.Atuadores {
			if a.AtuadorID == id {
				return true
			}
		}
	case mensagens.ElementoParque:
		return t.Parque.ParqueID == id
	}
	return false
}

// substituirOuAcrescentar troca o elemento com o mesmo id, ou acrescenta-o.
func substituirOuAcrescentar[T any](lista []T, novo T, id func(T) string, ident string) []T {
	for i := range lista {
		if id(lista[i]) == ident {
			lista[i] = novo
			return lista
		}
	}
	return append(lista, novo)
}

// respostaDeValidacao traduz um erro da validação da topologia no código e na mensagem de resposta.
func respostaDeValidacao(err error) mensagens.RespostaGestor {
	var et *topologia.ErroTopologia
	if errors.As(err, &et) {
		return gestor.Erro(et.Codigo, et.Detalhe)
	}
	return gestor.Erro(mensagens.CodigoInvalido, err.Error())
}

// respostaDeErro traduz um erro do C9 no código da resposta. msgConf é a mensagem de CONFLITO deste comando.
func respostaDeErro(log *slog.Logger, err error, msgConf string) mensagens.RespostaGestor {
	switch {
	case errors.Is(err, acessobd.ErrConflito):
		return gestor.Erro(mensagens.CodigoConflito, msgConf)
	case errors.Is(err, acessobd.ErrDuplicado):
		return gestor.Erro(mensagens.CodigoConflito, "já existe um elemento com este identificador")
	case errors.Is(err, acessobd.ErrInvalido):
		return gestor.Erro(mensagens.CodigoInvalido, err.Error())
	case errors.Is(err, acessobd.ErrNaoEncontrado):
		return gestor.Erro(mensagens.CodigoNaoEncontrado, err.Error())
	}
	log.Error("erro ao falar com o acesso a dados", "erro", err)
	return gestor.Erro(mensagens.CodigoErroInterno, "erro interno")
}

func respostaPtr(r mensagens.RespostaGestor) *mensagens.RespostaGestor { return &r }
