package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Tipos de projeção do modelo de leitura do C0 (T24). São também os que o C9 aceita em leitura.projecao.
const (
	projEspaco       = "ESPACO"
	projParque       = "PARQUE"
	projConfiguracao = "CONFIGURACAO"
	projAtribuicao   = "ATRIBUICAO"
	projAlerta       = "ALERTA"
	projPrevisao     = "PREVISAO"
	projIndicador    = "INDICADOR"
	projSimulacao    = "SIMULACAO"
)

// tiposProjecao, pela ordem da tabela da T24.
var tiposProjecao = []string{projEspaco, projParque, projConfiguracao, projAtribuicao, projAlerta, projPrevisao, projIndicador, projSimulacao}

// topicosProjecao são os tópicos de resultado que o C0 consome.
var topicosProjecao = []string{
	mensagens.TopicoEstado, mensagens.TopicoConfiguracao, mensagens.TopicoAlocacoes, mensagens.TopicoAlertas,
	mensagens.TopicoPrevisoes, mensagens.TopicoIndicadores, mensagens.TopicoSimulacaoResultados,
}

// retencaoTerminadas: atribuições terminadas e alertas resolvidos ficam visíveis este tempo e depois saem.
const retencaoTerminadas = 24 * time.Hour

// errIgnorada: a mensagem não alimenta nenhuma projeção (por exemplo, um evento de alocação sem atribuição).
var errIgnorada = errors.New("mensagem sem projeção")

// LeitorProjecoes é o que as rotas GET leem.
type LeitorProjecoes interface {
	// Lista devolve os itens de um tipo de projeção (por exemplo "ESPACO", "ATRIBUICAO"), ordenados pela chave.
	Lista(tipo string) []json.RawMessage
}

// item é uma linha de projeção em memória.
type item struct {
	dados        json.RawMessage
	atualizadoEm time.Time
}

// Projecoes é o modelo de leitura do C0 (CQRS): o último valor de cada chave, por tipo, alimentado pelos tópicos
// de resultado. Responde às leituras sem tocar no caminho de escrita do estado.
//
// O C0 é uma única instância: a projeção vive em memória deste processo (com cópia no C9, para o arranque). Duas
// instâncias teriam duas memórias independentes, cada uma com o seu SSE; para escalar seria preciso partilhar a
// projeção, o que fica fora do MVP.
type Projecoes struct {
	mu    sync.RWMutex
	dados map[string]map[string]item
}

// NovasProjecoes cria um modelo de leitura vazio.
func NovasProjecoes() *Projecoes {
	p := &Projecoes{dados: map[string]map[string]item{}}
	for _, t := range tiposProjecao {
		p.dados[t] = map[string]item{}
	}
	return p
}

// Alteracao é o efeito de uma mensagem numa projeção.
type Alteracao struct {
	Tipo, Chave  string
	Dados        json.RawMessage // nil quando Remover
	Remover      bool
	AtualizadoEm time.Time
}

// Aplicar põe uma mensagem na projeção. mudou=false quando os dados são iguais aos que já estavam (ou a remoção
// é de algo que não existia). errIgnorada quando a mensagem não alimenta nenhuma projeção.
func (p *Projecoes) Aplicar(m kafka.Mensagem) (Alteracao, bool, error) {
	a, err := alteracaoDe(m)
	if err != nil {
		return a, false, err
	}
	return a, p.guardar(a), nil
}

// guardar aplica uma alteração na memória e diz se mudou alguma coisa.
func (p *Projecoes) guardar(a Alteracao) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	porChave, ok := p.dados[a.Tipo]
	if !ok {
		return false
	}
	atual, existe := porChave[a.Chave]
	if a.Remover {
		delete(porChave, a.Chave)
		return existe
	}
	if existe && bytes.Equal(atual.dados, a.Dados) {
		return false
	}
	porChave[a.Chave] = item{dados: a.Dados, atualizadoEm: a.AtualizadoEm}
	return true
}

// alteracaoDe traduz uma mensagem de um tópico de resultado para (tipo, chave, dados), pela tabela da T24.
func alteracaoDe(m kafka.Mensagem) (Alteracao, error) {
	env := m.Envelope
	a := Alteracao{Dados: json.RawMessage(env.Payload), AtualizadoEm: env.CriadoEm}
	var err error
	switch {
	case m.Topico == mensagens.TopicoEstado && env.Tipo == mensagens.TipoEstadoEspaco:
		var v mensagens.EstadoEspacoMsg
		err = mensagens.Desembrulhar(env, env.Tipo, &v)
		a.Tipo, a.Chave = projEspaco, v.EspacoID
	case m.Topico == mensagens.TopicoEstado && env.Tipo == mensagens.TipoEstadoParque:
		var v mensagens.EstadoParqueMsg
		err = mensagens.Desembrulhar(env, env.Tipo, &v)
		a.Tipo, a.Chave = projParque, v.ParqueID
	case m.Topico == mensagens.TopicoConfiguracao:
		var v mensagens.ElementoConfiguracao
		err = mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &v)
		a.Tipo, a.Chave, a.Remover = projConfiguracao, m.Chave, v.Removido
		if a.Chave == "" {
			a.Chave = mensagens.ChaveConfiguracao(string(v.Tipo), v.ID)
		}
	case m.Topico == mensagens.TopicoAlocacoes:
		var v mensagens.EventoAlocacao
		err = mensagens.Desembrulhar(env, mensagens.TipoEventoAlocacaoMsg, &v)
		if err == nil && v.Atribuicao == nil {
			return a, errIgnorada
		}
		if err == nil {
			a.Tipo, a.Chave = projAtribuicao, v.Atribuicao.AtribuicaoID
			a.Dados, err = json.Marshal(v.Atribuicao)
		}
	case m.Topico == mensagens.TopicoAlertas:
		var v mensagens.Alerta
		err = mensagens.Desembrulhar(env, mensagens.TipoAlerta, &v)
		a.Tipo, a.Chave = projAlerta, v.AlertaID
	case m.Topico == mensagens.TopicoPrevisoes:
		var v mensagens.Previsao
		err = mensagens.Desembrulhar(env, mensagens.TipoPrevisao, &v)
		a.Tipo, a.Chave = projPrevisao, string(v.TipoEspaco)
	case m.Topico == mensagens.TopicoIndicadores:
		var v mensagens.Indicador
		err = mensagens.Desembrulhar(env, mensagens.TipoIndicador, &v)
		a.Tipo, a.Chave = projIndicador, mensagens.ChaveIndicador(v.Nome, v.Ambito)
	case m.Topico == mensagens.TopicoSimulacaoResultados:
		var v mensagens.ResultadoSimulacao
		err = mensagens.Desembrulhar(env, mensagens.TipoResultadoSimulacao, &v)
		a.Tipo, a.Chave = projSimulacao, v.CenarioID
	default:
		return a, errIgnorada
	}
	if err != nil {
		return a, fmt.Errorf("%s/%d@%d (%s): %w", m.Topico, m.Particao, m.Posicao, env.Tipo, err)
	}
	if a.Chave == "" {
		return a, fmt.Errorf("%s/%d@%d (%s): sem chave de projeção", m.Topico, m.Particao, m.Posicao, env.Tipo)
	}
	if a.Remover {
		a.Dados = nil
	}
	return a, nil
}

// Listar devolve os itens de um tipo, ordenados pela chave (nunca nil).
func (p *Projecoes) Listar(tipo string) []json.RawMessage {
	p.mu.RLock()
	defer p.mu.RUnlock()
	porChave := p.dados[tipo]
	chaves := make([]string, 0, len(porChave))
	for k := range porChave {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	out := make([]json.RawMessage, 0, len(chaves))
	for _, k := range chaves {
		out = append(out, porChave[k].dados)
	}
	return out
}

// Lista cumpre LeitorProjecoes.
func (p *Projecoes) Lista(tipo string) []json.RawMessage { return p.Listar(tipo) }

// Obter devolve um item.
func (p *Projecoes) Obter(tipo, chave string) (json.RawMessage, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	it, ok := p.dados[tipo][chave]
	return it.dados, ok
}

// Quantos devolve o número de itens de um tipo.
func (p *Projecoes) Quantos(tipo string) int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.dados[tipo])
}

// Carregar repõe itens lidos do C9 (leitura.carregar), sem os tratar como alterações.
func (p *Projecoes) Carregar(tipo, chave string, dados json.RawMessage, atualizadoEm time.Time) {
	p.guardar(Alteracao{Tipo: tipo, Chave: chave, Dados: dados, AtualizadoEm: atualizadoEm})
}

// Expirar retira as atribuições terminadas (TERMINADA, REALOCADA, CANCELADA) e os alertas RESOLVIDO atualizados
// antes de `antesDe`, e devolve as remoções (para persistir e difundir).
func (p *Projecoes) Expirar(antesDe time.Time) []Alteracao {
	p.mu.Lock()
	defer p.mu.Unlock()
	var fora []Alteracao
	for _, tipo := range []string{projAtribuicao, projAlerta} {
		for chave, it := range p.dados[tipo] {
			if it.atualizadoEm.Before(antesDe) && terminado(tipo, it.dados) {
				delete(p.dados[tipo], chave)
				fora = append(fora, Alteracao{Tipo: tipo, Chave: chave, Remover: true, AtualizadoEm: antesDe})
			}
		}
	}
	sort.Slice(fora, func(i, j int) bool { return fora[i].Tipo+fora[i].Chave < fora[j].Tipo+fora[j].Chave })
	return fora
}

// terminado diz se uma atribuição ou um alerta já não está em curso.
func terminado(tipo string, dados json.RawMessage) bool {
	var v struct {
		Estado string `json:"estado"`
	}
	if json.Unmarshal(dados, &v) != nil {
		return false
	}
	switch tipo {
	case projAtribuicao:
		switch mensagens.EstadoAtribuicao(v.Estado) {
		case mensagens.AtribuicaoTerminada, mensagens.AtribuicaoRealocada, mensagens.AtribuicaoCancelada:
			return true
		}
	case projAlerta:
		return mensagens.EstadoAlerta(v.Estado) == mensagens.AlertaResolvido
	}
	return false
}

// projecoesVazias responde com listas vazias (testes que não precisam de projeções).
type projecoesVazias struct{}

func (projecoesVazias) Lista(string) []json.RawMessage { return []json.RawMessage{} }

// filtrarPorCampo devolve os itens cujo campo de texto de primeiro nível é igual ao valor.
// Campo vazio ou valor vazio: devolve tudo.
func filtrarPorCampo(itens []json.RawMessage, campo, valor string) []json.RawMessage {
	if campo == "" || valor == "" {
		return itens
	}
	out := []json.RawMessage{}
	for _, it := range itens {
		var m map[string]any
		if json.Unmarshal(it, &m) != nil {
			continue
		}
		if s, ok := m[campo].(string); ok && s == valor {
			out = append(out, it)
		}
	}
	return out
}
