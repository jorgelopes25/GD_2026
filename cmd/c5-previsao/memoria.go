package main

import (
	"fmt"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// guardarEscalas: escalas cuja partida passou há mais do que isto saem da memória.
const guardarEscalas = 24 * time.Hour

// Memoria é o que o C5 sabe do terminal, alimentado pelos tópicos configuracao, estado e escalas. Os
// consumidores escrevem e o ciclo de previsão lê uma cópia (Entrada), em goroutines diferentes.
type Memoria struct {
	mu      sync.Mutex
	cais    map[string]mensagens.EstadoOperacional // só espaços do tipo CAIS
	versoes map[string]int                         // espaço → última versão de configuração aplicada
	estados map[string]mensagens.EstadoEspaco
	escalas map[string]mensagens.Escala // servico_id → última versão da escala
}

// NovaMemoria cria uma memória vazia.
func NovaMemoria() *Memoria {
	return &Memoria{cais: map[string]mensagens.EstadoOperacional{}, versoes: map[string]int{},
		estados: map[string]mensagens.EstadoEspaco{}, escalas: map[string]mensagens.Escala{}}
}

// AplicarConfiguracao acompanha os cais da topologia. Só interessam espaços; versões antigas são ignoradas (a
// releitura do tópico compactado não volta atrás).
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
	if e.Removido {
		delete(m.cais, e.ID)
		return nil
	}
	esp, err := e.Espaco()
	if err != nil {
		return err
	}
	if esp.Tipo != mensagens.EspacoCais {
		delete(m.cais, esp.EspacoID) // pode ter deixado de ser cais
		return nil
	}
	m.cais[esp.EspacoID] = esp.EstadoOperacional
	return nil
}

// AplicarEstado guarda o último estado de cada espaço. O estado do parque é ignorado.
func (m *Memoria) AplicarEstado(env mensagens.Envelope) error {
	if env.Tipo != mensagens.TipoEstadoEspaco {
		return nil
	}
	var e mensagens.EstadoEspacoMsg
	if err := mensagens.Desembrulhar(env, mensagens.TipoEstadoEspaco, &e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.estados[e.EspacoID] = e.Estado
	return nil
}

// AplicarEscala guarda a última versão da escala de cada serviço.
func (m *Memoria) AplicarEscala(env mensagens.Envelope) error {
	var e mensagens.Escala
	if err := mensagens.Desembrulhar(env, mensagens.TipoEscala, &e); err != nil {
		return err
	}
	if e.ServicoID == "" {
		return fmt.Errorf("escala sem servico_id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.escalas[e.ServicoID] = e
	return nil
}

// Entrada copia o que o modelo precisa: os cais ATIVOS (capacidade), os que estão ocupados e as escalas que
// ainda podem contar (partida depois de agora). Aproveita para esquecer as escalas antigas.
func (m *Memoria) Entrada(agora time.Time) Entrada {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := Entrada{Agora: agora, Ocupados: map[string]bool{}, Presentes: map[string]string{}}
	for id, op := range m.cais {
		if op != mensagens.OperacionalAtivo {
			continue
		}
		e.Capacidade++
		e.Ocupados[id] = m.estados[id] == mensagens.EspacoOcupado
	}
	for id, s := range m.escalas {
		if s.PartidaPrevista.Before(agora.Add(-guardarEscalas)) {
			delete(m.escalas, id)
			continue
		}
		if s.PartidaPrevista.After(agora) {
			e.Escalas = append(e.Escalas, s)
		}
	}
	return e
}
