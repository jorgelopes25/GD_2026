package main

import (
	"fmt"
	"sort"
	"sync"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Topologia guarda o que o C2 precisa do tópico configuracao: o tipo de cada espaço, as fontes e o parque.
// O seguidor da configuração escreve e o aplicador lê, em goroutines diferentes.
type Topologia struct {
	mu      sync.RWMutex
	espacos map[string]mensagens.TipoEspaco
	fontes  map[string]mensagens.Fonte
	parque  *mensagens.Parque
	versoes map[string]int // "TIPO:id" -> última versão aplicada, também para elementos removidos
}

// NovaTopologia cria uma topologia vazia.
func NovaTopologia() *Topologia {
	return &Topologia{espacos: map[string]mensagens.TipoEspaco{}, fontes: map[string]mensagens.Fonte{}, versoes: map[string]int{}}
}

// Aplicar põe um elemento na topologia. Versões iguais ou mais antigas são ignoradas, para que a releitura do
// tópico compactado não volte atrás. Devolve true se o parque mudou (a capacidade tem de ir ao C9).
func (t *Topologia) Aplicar(e mensagens.ElementoConfiguracao) (bool, error) {
	if err := e.Validar(); err != nil {
		return false, fmt.Errorf("elemento de configuração inválido: %w", err)
	}
	chave := mensagens.ChaveConfiguracao(string(e.Tipo), e.ID)

	t.mu.Lock()
	defer t.mu.Unlock()
	if atual, ok := t.versoes[chave]; ok && e.Versao <= atual {
		return false, nil
	}
	t.versoes[chave] = e.Versao

	switch e.Tipo {
	case mensagens.ElementoEspaco:
		if e.Removido {
			delete(t.espacos, e.ID)
			return false, nil
		}
		esp, err := e.Espaco()
		if err != nil {
			return false, err
		}
		t.espacos[esp.EspacoID] = esp.Tipo
	case mensagens.ElementoFonte:
		if e.Removido {
			delete(t.fontes, e.ID)
			return false, nil
		}
		f, err := e.Fonte()
		if err != nil {
			return false, err
		}
		t.fontes[f.FonteID] = f
	case mensagens.ElementoParque:
		if e.Removido {
			t.parque = nil
			return false, nil
		}
		p, err := e.Parque()
		if err != nil {
			return false, err
		}
		t.parque = &p
		return true, nil
	}
	return false, nil
}

// AplicarEnvelope lê um envelope do tópico configuracao e aplica o elemento.
func (t *Topologia) AplicarEnvelope(env mensagens.Envelope) (bool, error) {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return false, err
	}
	return t.Aplicar(e)
}

// TipoEspaco devolve o tipo de um espaço, ou false se não está na topologia.
func (t *Topologia) TipoEspaco(id string) (mensagens.TipoEspaco, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	tipo, ok := t.espacos[id]
	return tipo, ok
}

// TipoFonte devolve o tipo de uma fonte, ou "" se não está na topologia.
func (t *Topologia) TipoFonte(id string) mensagens.TipoFonte {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.fontes[id].TipoFonte
}

// Fonte devolve uma fonte da topologia.
func (t *Topologia) Fonte(id string) (mensagens.Fonte, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	f, ok := t.fontes[id]
	return f, ok
}

// Fontes devolve as fontes da topologia, ordenadas por identificador.
func (t *Topologia) Fontes() []mensagens.Fonte {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]mensagens.Fonte, 0, len(t.fontes))
	for _, f := range t.fontes {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FonteID < out[j].FonteID })
	return out
}

// Parque devolve o parque da topologia.
func (t *Topologia) Parque() (mensagens.Parque, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.parque == nil {
		return mensagens.Parque{}, false
	}
	return *t.parque, true
}

// Espacos devolve os identificadores dos espaços, ordenados.
func (t *Topologia) Espacos() []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	ids := make([]string, 0, len(t.espacos))
	for id := range t.espacos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
