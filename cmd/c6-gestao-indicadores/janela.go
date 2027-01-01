package main

import (
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Janela é o histórico recente que alimenta os indicadores: os espaços da topologia, os intervalos de ocupação
// de cada espaço e os instantes das entradas, saídas, atribuições, realocações confirmadas e anomalias.
//
// Os consumidores escrevem e o ciclo de cálculo lê uma cópia (Copia), em goroutines diferentes. Cada contagem
// guarda-se por identificador (evento_id, atribuicao_id, anomalia_id): uma reentrega ou a releitura do tópico
// no arranque não conta duas vezes.
type Janela struct {
	mu sync.Mutex

	espacos map[string]EspacoInd // só CAIS e LUGAR
	versoes map[string]int       // espaço → última versão de configuração aplicada

	ocupacao map[string]*ocupacaoEspaco

	entradas    map[string]time.Time // evento_id → instante
	saidas      map[string]time.Time
	atribuicoes map[string]time.Time // atribuicao_id → instante
	realocacoes map[string]time.Time // atribuicao_id da proposta confirmada → instante
	anomalias   map[string]Marca     // anomalia_id → fonte e instante
}

// EspacoInd é o que os indicadores precisam de um espaço.
type EspacoInd struct {
	Tipo mensagens.TipoEspaco
	Zona string
}

// Intervalo é um período OCUPADO de um espaço, [Inicio, Fim). Fim nulo: continua ocupado.
//
// Libertado diz se terminou em LIVRE (só esses contam para a permanência; DESCONHECIDO não é uma saída).
// InicioConhecido é falso quando o primeiro estado visto do espaço já era OCUPADO: a ocupação começou antes do
// que a janela guarda, e a sua duração não é uma permanência completa.
type Intervalo struct {
	Inicio          time.Time
	Fim             *time.Time
	Libertado       bool
	InicioConhecido bool
}

// Marca é uma anomalia: a fonte (vazia se não tem) e o instante de deteção.
type Marca struct {
	FonteID string
	Em      time.Time
}

type ocupacaoEspaco struct {
	intervalos []Intervalo
	ultimo     time.Time // alterado_em da última mensagem aplicada
	visto      bool
}

// NovaJanela cria uma janela vazia.
func NovaJanela() *Janela {
	return &Janela{
		espacos: map[string]EspacoInd{}, versoes: map[string]int{}, ocupacao: map[string]*ocupacaoEspaco{},
		entradas: map[string]time.Time{}, saidas: map[string]time.Time{}, atribuicoes: map[string]time.Time{},
		realocacoes: map[string]time.Time{}, anomalias: map[string]Marca{},
	}
}

// Aplicar encaminha uma mensagem pelo tópico de onde veio. Tipos que não interessam são ignorados sem erro.
func (j *Janela) Aplicar(topico string, env mensagens.Envelope) error {
	switch topico {
	case mensagens.TopicoConfiguracao:
		return j.AplicarConfiguracao(env)
	case mensagens.TopicoEstado:
		return j.AplicarEstado(env)
	case mensagens.TopicoEventosValidados:
		return j.AplicarEvento(env)
	case mensagens.TopicoAlocacoes:
		return j.AplicarAlocacao(env)
	case mensagens.TopicoAnomalias:
		return j.AplicarAnomalia(env)
	}
	return nil
}

// AplicarConfiguracao acompanha os cais e lugares da topologia. Versões antigas são ignoradas.
func (j *Janela) AplicarConfiguracao(env mensagens.Envelope) error {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return err
	}
	if e.Tipo != mensagens.ElementoEspaco {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if v, ok := j.versoes[e.ID]; ok && e.Versao <= v {
		return nil
	}
	j.versoes[e.ID] = e.Versao
	if e.Removido {
		delete(j.espacos, e.ID)
		return nil
	}
	esp, err := e.Espaco()
	if err != nil {
		return err
	}
	if esp.Tipo != mensagens.EspacoCais && esp.Tipo != mensagens.EspacoLugar {
		delete(j.espacos, esp.EspacoID) // pode ter deixado de ser cais ou lugar
		return nil
	}
	j.espacos[esp.EspacoID] = EspacoInd{Tipo: esp.Tipo, Zona: esp.Zona}
	return nil
}

// AplicarEstado abre ou fecha o intervalo de ocupação do espaço no instante alterado_em. O C2 republica o
// estado sem mudança (por exemplo, a cada evento de presença): só as transições contam. O estado do parque
// (estado_parque) não interessa aqui.
func (j *Janela) AplicarEstado(env mensagens.Envelope) error {
	if env.Tipo == mensagens.TipoEstadoParque {
		return nil
	}
	var m mensagens.EstadoEspacoMsg
	if err := mensagens.Desembrulhar(env, mensagens.TipoEstadoEspaco, &m); err != nil {
		return err
	}
	if err := m.Validar(); err != nil {
		return err
	}
	em := m.AlteradoEm.UTC()
	j.mu.Lock()
	defer j.mu.Unlock()
	o := j.ocupacao[m.EspacoID]
	if o == nil {
		o = &ocupacaoEspaco{}
		j.ocupacao[m.EspacoID] = o
	}
	if o.visto && em.Before(o.ultimo) {
		return nil // fora de ordem: a chave é o espaço, por isso só acontece com relógios desacertados
	}
	primeiro := !o.visto
	o.visto, o.ultimo = true, em
	aberto := len(o.intervalos) > 0 && o.intervalos[len(o.intervalos)-1].Fim == nil
	switch {
	case m.Estado == mensagens.EspacoOcupado && !aberto:
		o.intervalos = append(o.intervalos, Intervalo{Inicio: em, InicioConhecido: !primeiro})
	case m.Estado != mensagens.EspacoOcupado && aberto:
		ultimo := &o.intervalos[len(o.intervalos)-1]
		fim := em
		ultimo.Fim, ultimo.Libertado = &fim, m.Estado == mensagens.EspacoLivre
	}
	return nil
}

// AplicarEvento conta as ENTRADA e SAIDA validadas, no instante do evento.
func (j *Janela) AplicarEvento(env mensagens.Envelope) error {
	var e mensagens.EventoValidado
	if err := mensagens.Desembrulhar(env, mensagens.TipoEventoValidado, &e); err != nil {
		return err
	}
	if e.EventoID == "" {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	switch e.TipoEvento {
	case mensagens.EventoEntrada:
		j.entradas[e.EventoID] = e.Timestamp.UTC()
	case mensagens.EventoSaida:
		j.saidas[e.EventoID] = e.Timestamp.UTC()
	}
	return nil
}

// AplicarAlocacao conta as atribuições e as realocações confirmadas. Uma realocação confirmada é a DECISAO
// que põe ATIVA uma proposta (substitui_id preenchido); as outras decisões (rejeição, cancelamento) não contam.
// O C4 republica eventos que ficaram por publicar: a contagem é por atribuicao_id.
func (j *Janela) AplicarAlocacao(env mensagens.Envelope) error {
	var e mensagens.EventoAlocacao
	if err := mensagens.Desembrulhar(env, mensagens.TipoEventoAlocacaoMsg, &e); err != nil {
		return err
	}
	if e.Atribuicao == nil || e.Atribuicao.AtribuicaoID == "" {
		return nil
	}
	a := e.Atribuicao
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case e.Tipo == mensagens.EventoAlocAtribuicao:
		j.atribuicoes[a.AtribuicaoID] = e.OcorridoEm.UTC()
	case e.Tipo == mensagens.EventoAlocDecisao && a.Estado == mensagens.AtribuicaoAtiva && a.SubstituiID != nil:
		j.realocacoes[a.AtribuicaoID] = e.OcorridoEm.UTC()
	}
	return nil
}

// AplicarAnomalia conta a anomalia, com a fonte (se tiver), no instante de deteção.
func (j *Janela) AplicarAnomalia(env mensagens.Envelope) error {
	var a mensagens.Anomalia
	if err := mensagens.Desembrulhar(env, mensagens.TipoAnomalia, &a); err != nil {
		return err
	}
	if a.AnomaliaID == "" {
		return nil
	}
	m := Marca{Em: a.DetetadoEm.UTC()}
	if a.FonteID != nil {
		m.FonteID = *a.FonteID
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.anomalias[a.AnomaliaID] = m
	return nil
}

// Descartar esquece o que terminou antes de limite (agora − 2×janela): nenhum cálculo volta a precisar.
func (j *Janela) Descartar(limite time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, o := range j.ocupacao {
		manter := o.intervalos[:0]
		for _, iv := range o.intervalos {
			if iv.Fim == nil || iv.Fim.After(limite) {
				manter = append(manter, iv)
			}
		}
		o.intervalos = manter
	}
	for _, m := range []map[string]time.Time{j.entradas, j.saidas, j.atribuicoes, j.realocacoes} {
		for id, t := range m {
			if t.Before(limite) {
				delete(m, id)
			}
		}
	}
	for id, a := range j.anomalias {
		if a.Em.Before(limite) {
			delete(j.anomalias, id)
		}
	}
}

// Dados é uma cópia da janela, para calcular fora do lock.
type Dados struct {
	Espacos     map[string]EspacoInd
	Ocupacao    map[string][]Intervalo
	Entradas    []time.Time
	Saidas      []time.Time
	Atribuicoes []time.Time
	Realocacoes []time.Time
	Anomalias   []Marca
}

// Copia devolve uma cópia independente da janela.
func (j *Janela) Copia() Dados {
	j.mu.Lock()
	defer j.mu.Unlock()
	d := Dados{Espacos: make(map[string]EspacoInd, len(j.espacos)), Ocupacao: make(map[string][]Intervalo, len(j.ocupacao)),
		Entradas: instantes(j.entradas), Saidas: instantes(j.saidas), Atribuicoes: instantes(j.atribuicoes),
		Realocacoes: instantes(j.realocacoes), Anomalias: make([]Marca, 0, len(j.anomalias))}
	for id, e := range j.espacos {
		d.Espacos[id] = e
	}
	for id, o := range j.ocupacao {
		ivs := make([]Intervalo, len(o.intervalos))
		for i, iv := range o.intervalos {
			ivs[i] = iv
			if iv.Fim != nil {
				fim := *iv.Fim
				ivs[i].Fim = &fim
			}
		}
		d.Ocupacao[id] = ivs
	}
	for _, a := range j.anomalias {
		d.Anomalias = append(d.Anomalias, a)
	}
	return d
}

func instantes(m map[string]time.Time) []time.Time {
	out := make([]time.Time, 0, len(m))
	for _, t := range m {
		out = append(out, t)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Before(out[b]) })
	return out
}
