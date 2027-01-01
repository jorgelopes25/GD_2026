package main

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// guardarEscalas: escalas cuja partida passou há mais do que isto saem da memória.
const guardarEscalas = 24 * time.Hour

// Memoria é o que o C4 sabe do terminal: topologia (configuracao), ocupação (estado), escalas e atribuições em
// vigor. Os consumidores escrevem e o ciclo lê uma fotografia, em goroutines diferentes.
type Memoria struct {
	mu        sync.Mutex
	espacos   map[string]alocacao.Espaco
	versoes   map[string]int // espaço → última versão de configuração aplicada
	ocupados  map[string]bool
	escalas   map[string]mensagens.Escala     // servico_id → última versão
	atrib     map[string]mensagens.Atribuicao // atribuicao_id → atribuição em vigor (PROPOSTA, ATIVA, EM_CURSO)
	semEspaco map[string]bool                 // serviços (ou "realocacao:<id>") para os quais já se publicou SEM_ESPACO

	alteradoEm map[string]time.Time            // espaço → instante do último estado aplicado (os mais antigos são ignorados)
	alemPrazo  map[string]bool                 // espaços com uma viatura que ficou para além do fim da reserva
	rejeitados map[string]map[string]time.Time // atribuição original → cais rejeitado → quando
	avisados   map[string]bool                 // atribuições originais cujo CONFLITO já foi publicado

	atuadores      map[string]mensagens.Atuador // atuador_id → painel de sinalização (T28)
	versoesAtuador map[string]int
}

// NovaMemoria cria uma memória vazia.
func NovaMemoria() *Memoria {
	return &Memoria{espacos: map[string]alocacao.Espaco{}, versoes: map[string]int{}, ocupados: map[string]bool{},
		escalas: map[string]mensagens.Escala{}, atrib: map[string]mensagens.Atribuicao{}, semEspaco: map[string]bool{},
		alteradoEm: map[string]time.Time{}, alemPrazo: map[string]bool{}, rejeitados: map[string]map[string]time.Time{},
		avisados: map[string]bool{}, atuadores: map[string]mensagens.Atuador{}, versoesAtuador: map[string]int{}}
}

// AplicarConfiguracao acompanha os espaços da topologia. Versões antigas são ignoradas. Fechar um cais tem efeito
// no ciclo seguinte (RNF09). Uma mudança na topologia pode resolver um SEM_ESPACO: volta a poder avisar.
func (m *Memoria) AplicarConfiguracao(env mensagens.Envelope) error {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return err
	}
	if e.Tipo == mensagens.ElementoAtuador {
		return m.aplicarAtuador(e)
	}
	if e.Tipo != mensagens.ElementoEspaco {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.versoes[e.ID]; ok && e.Versao <= v {
		return nil
	}
	m.versoes[e.ID] = e.Versao
	clear(m.semEspaco)
	if e.Removido {
		delete(m.espacos, e.ID)
		return nil
	}
	esp, err := e.Espaco()
	if err != nil {
		return err
	}
	m.espacos[esp.EspacoID] = alocacao.EspacoDe(esp)
	return nil
}

// aplicarAtuador acompanha os painéis de sinalização (só SINALIZACAO: Atuador.Validar recusa os outros, RNF12).
func (m *Memoria) aplicarAtuador(e mensagens.ElementoConfiguracao) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.versoesAtuador[e.ID]; ok && e.Versao <= v {
		return nil
	}
	m.versoesAtuador[e.ID] = e.Versao
	if e.Removido {
		delete(m.atuadores, e.ID)
		return nil
	}
	a, err := e.Atuador()
	if err != nil {
		return err
	}
	if err := a.Validar(); err != nil {
		delete(m.atuadores, e.ID)
		return err
	}
	m.atuadores[a.AtuadorID] = a
	return nil
}

// Atuadores devolve os painéis ativos, por atuador_id.
func (m *Memoria) Atuadores() []mensagens.Atuador {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []mensagens.Atuador
	for _, a := range m.atuadores {
		if a.Ativo {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AtuadorID < out[j].AtuadorID })
	return out
}

// AplicarEstado guarda se cada espaço está ocupado (sem reagir: o C4 reage pelo Alocador.ReagirEstado).
func (m *Memoria) AplicarEstado(env mensagens.Envelope) error {
	e, ok, err := estadoDe(env)
	if err != nil || !ok {
		return err
	}
	m.CarregarEstados([]mensagens.EstadoEspacoMsg{e})
	return nil
}

// estadoDe lê um estado de espaço; ok é falso para o estado do parque, que o C4 ignora.
func estadoDe(env mensagens.Envelope) (mensagens.EstadoEspacoMsg, bool, error) {
	var e mensagens.EstadoEspacoMsg
	if env.Tipo != mensagens.TipoEstadoEspaco {
		return e, false, nil
	}
	if err := mensagens.Desembrulhar(env, mensagens.TipoEstadoEspaco, &e); err != nil {
		return e, false, err
	}
	return e, true, nil
}

// CarregarEstados aplica uma lista de estados (a fotografia do C9 no arranque, ou um estado do tópico). Um estado
// mais antigo do que o último aplicado a esse espaço é ignorado: o consumidor do tópico começa um pouco antes da
// fotografia e não pode voltar atrás.
func (m *Memoria) CarregarEstados(estados []mensagens.EstadoEspacoMsg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range estados {
		if ultimo, ok := m.alteradoEm[e.EspacoID]; ok && e.AlteradoEm.Before(ultimo) {
			continue
		}
		m.alteradoEm[e.EspacoID] = e.AlteradoEm
		m.ocupados[e.EspacoID] = e.Estado == mensagens.EspacoOcupado
		if e.Estado != mensagens.EspacoOcupado {
			delete(m.alemPrazo, e.EspacoID)
		}
	}
}

// Transicao diz como o estado recebido muda o espaço: aceite é falso se for mais antigo do que o já aplicado;
// antes e depois são "ocupado" antes e depois.
func (m *Memoria) Transicao(e mensagens.EstadoEspacoMsg) (antes, depois, aceite bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ultimo, ok := m.alteradoEm[e.EspacoID]; ok && e.AlteradoEm.Before(ultimo) {
		return false, false, false
	}
	return m.ocupados[e.EspacoID], e.Estado == mensagens.EspacoOcupado, true
}

// AplicarEscala guarda a última versão da escala de um serviço. Uma escala nova ou alterada volta a permitir o
// aviso SEM_ESPACO para esse serviço.
func (m *Memoria) AplicarEscala(e mensagens.Escala) error {
	if e.ServicoID == "" {
		return fmt.Errorf("escala sem servico_id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if antiga, ok := m.escalas[e.ServicoID]; !ok || !mesmaEscala(antiga, e) {
		delete(m.semEspaco, e.ServicoID)
	}
	m.escalas[e.ServicoID] = e
	return nil
}

func mesmaEscala(a, b mensagens.Escala) bool {
	texto := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	return a.TipoViatura == b.TipoViatura && a.ComprimentoM == b.ComprimentoM && texto(a.EspacoPreferido) == texto(b.EspacoPreferido) &&
		a.ChegadaPrevista.Equal(b.ChegadaPrevista) && a.PartidaPrevista.Equal(b.PartidaPrevista)
}

// GuardarAtribuicao regista uma atribuição. Só as que estão em vigor ficam em memória.
func (m *Memoria) GuardarAtribuicao(a mensagens.Atribuicao) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if alocacao.ReservaDe(a).EmVigor() {
		m.atrib[a.AtribuicaoID] = a
		delete(m.semEspaco, a.ServicoID)
	} else {
		delete(m.atrib, a.AtribuicaoID)
	}
}

// MarcarSemEspaco devolve verdadeiro na primeira vez que um serviço fica sem espaço (até a situação mudar).
func (m *Memoria) MarcarSemEspaco(servico string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.semEspaco[servico] {
		return false
	}
	m.semEspaco[servico] = true
	return true
}

// Atribuicao devolve uma atribuição em vigor.
func (m *Memoria) Atribuicao(id string) (mensagens.Atribuicao, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.atrib[id]
	return a, ok
}

// EmVigor devolve as atribuições em vigor, por início previsto e id.
func (m *Memoria) EmVigor() []mensagens.Atribuicao {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]mensagens.Atribuicao, 0, len(m.atrib))
	for _, a := range m.atrib {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].InicioPrevisto.Equal(out[j].InicioPrevisto) {
			return out[i].InicioPrevisto.Before(out[j].InicioPrevisto)
		}
		return out[i].AtribuicaoID < out[j].AtribuicaoID
	})
	return out
}

// Escala devolve a escala de um serviço.
func (m *Memoria) Escala(servico string) (mensagens.Escala, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.escalas[servico]
	return e, ok
}

// MarcarAlemPrazo regista que a viatura de um espaço ficou para além do fim da reserva (só serve para a descrição
// do conflito). Sai quando o espaço fica livre.
func (m *Memoria) MarcarAlemPrazo(espaco string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ocupados[espaco] {
		m.alemPrazo[espaco] = true
	}
}

// AlemPrazo diz se o espaço está ocupado por uma viatura que ficou para além do fim da reserva.
func (m *Memoria) AlemPrazo(espaco string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alemPrazo[espaco]
}

// Rejeitar regista que o cais foi rejeitado para a atribuição original.
func (m *Memoria) Rejeitar(original, espaco string, quando time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rejeitados[original] == nil {
		m.rejeitados[original] = map[string]time.Time{}
	}
	m.rejeitados[original][espaco] = quando
}

// Rejeitados devolve os cais rejeitados para a original há menos de janela (e esquece os mais antigos).
func (m *Memoria) Rejeitados(original string, agora time.Time, janela time.Duration) map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for espaco, quando := range m.rejeitados[original] {
		if agora.Sub(quando) < janela {
			out[espaco] = true
		} else {
			delete(m.rejeitados[original], espaco)
		}
	}
	return out
}

// MarcarAvisado devolve verdadeiro na primeira vez que o conflito de uma atribuição é avisado.
func (m *Memoria) MarcarAvisado(original string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.avisados[original] {
		return false
	}
	m.avisados[original] = true
	return true
}

// EsquecerConflito volta a permitir avisos para uma atribuição cujo conflito desapareceu.
func (m *Memoria) EsquecerConflito(original string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.avisados, original)
	delete(m.semEspaco, chaveSemEspacoRealocacao(original))
}

func chaveSemEspacoRealocacao(original string) string { return "realocacao:" + original }

// Fotografia é uma cópia do que o ciclo precisa, tirada de uma vez.
type Fotografia struct {
	Espacos  []alocacao.Espaco
	Reservas []alocacao.Reserva
	Ocupados map[string]bool
	// Pendentes são as escalas com chegada em [agora, agora+horizonte] sem atribuição em vigor, por chegada
	// prevista e depois servico_id.
	Pendentes []mensagens.Escala
}

// Fotografar copia a memória para um ciclo e esquece as escalas antigas.
func (m *Memoria) Fotografar(agora time.Time, horizonte time.Duration) Fotografia {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := Fotografia{Ocupados: make(map[string]bool, len(m.ocupados))}
	for _, e := range m.espacos {
		f.Espacos = append(f.Espacos, e)
	}
	sort.Slice(f.Espacos, func(i, j int) bool { return f.Espacos[i].ID < f.Espacos[j].ID })
	for id, o := range m.ocupados {
		f.Ocupados[id] = o
	}
	comAtribuicao := map[string]bool{}
	for _, a := range m.atrib {
		f.Reservas = append(f.Reservas, alocacao.ReservaDe(a))
		comAtribuicao[a.ServicoID] = true
	}
	sort.Slice(f.Reservas, func(i, j int) bool { return f.Reservas[i].AtribuicaoID < f.Reservas[j].AtribuicaoID })
	limite := agora.Add(horizonte)
	for id, s := range m.escalas {
		if s.PartidaPrevista.Before(agora.Add(-guardarEscalas)) {
			delete(m.escalas, id)
			continue
		}
		if comAtribuicao[id] || s.ChegadaPrevista.Before(agora) || s.ChegadaPrevista.After(limite) {
			continue
		}
		f.Pendentes = append(f.Pendentes, s)
	}
	sort.Slice(f.Pendentes, func(i, j int) bool {
		a, b := f.Pendentes[i], f.Pendentes[j]
		if !a.ChegadaPrevista.Equal(b.ChegadaPrevista) {
			return a.ChegadaPrevista.Before(b.ChegadaPrevista)
		}
		return a.ServicoID < b.ServicoID
	})
	return f
}

// Resumo conta o que está em memória (para o log de arranque).
func (m *Memoria) Resumo() (espacos, escalas, atribuicoes int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.espacos), len(m.escalas), len(m.atrib)
}
