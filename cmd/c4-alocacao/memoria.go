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
	semEspaco map[string]bool                 // serviços para os quais já se publicou SEM_ESPACO
}

// NovaMemoria cria uma memória vazia.
func NovaMemoria() *Memoria {
	return &Memoria{espacos: map[string]alocacao.Espaco{}, versoes: map[string]int{}, ocupados: map[string]bool{},
		escalas: map[string]mensagens.Escala{}, atrib: map[string]mensagens.Atribuicao{}, semEspaco: map[string]bool{}}
}

// AplicarConfiguracao acompanha os espaços da topologia. Versões antigas são ignoradas. Fechar um cais tem efeito
// no ciclo seguinte (RNF09). Uma mudança na topologia pode resolver um SEM_ESPACO: volta a poder avisar.
func (m *Memoria) AplicarConfiguracao(env mensagens.Envelope) error {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return err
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

// AplicarEstado guarda se cada espaço está ocupado. O estado do parque é ignorado.
func (m *Memoria) AplicarEstado(env mensagens.Envelope) error {
	if env.Tipo != mensagens.TipoEstadoEspaco {
		return nil
	}
	var e mensagens.EstadoEspacoMsg
	if err := mensagens.Desembrulhar(env, mensagens.TipoEstadoEspaco, &e); err != nil {
		return err
	}
	m.CarregarEstados([]mensagens.EstadoEspacoMsg{e})
	return nil
}

// CarregarEstados aplica uma lista de estados (a fotografia do C9 no arranque).
func (m *Memoria) CarregarEstados(estados []mensagens.EstadoEspacoMsg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range estados {
		m.ocupados[e.EspacoID] = e.Estado == mensagens.EspacoOcupado
	}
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
