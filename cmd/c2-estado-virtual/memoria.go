package main

import (
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// espacoMem é o estado de um espaço tal como está no C9.
// ultimoEventoID/Em só mudam quando o estado muda, como em estado_espaco (é a referência do controlo de concorrência).
type espacoMem struct {
	estado         mensagens.EstadoEspaco
	ultimoEventoID *string
	ultimoEventoEm *time.Time
	fontes         map[string]mensagens.SyncStatus
}

// Memoria é a cópia em memória do estado guardado no C9. O C9 continua a ser a referência: em caso de conflito,
// recarrega-se.
type Memoria struct {
	mu      sync.Mutex
	espacos map[string]*espacoMem
	parque  mensagens.EstadoParqueMsg
}

// NovaMemoria cria uma memória vazia.
func NovaMemoria() *Memoria {
	return &Memoria{espacos: map[string]*espacoMem{}}
}

// carregar substitui tudo pelo que veio do C9.
func (m *Memoria) carregar(espacos []mensagens.EstadoEspacoMsg, sinc []acessobd.Sincronizacao, parque mensagens.EstadoParqueMsg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.espacos = map[string]*espacoMem{}
	for _, e := range espacos {
		m.espacos[e.EspacoID] = &espacoMem{
			estado: e.Estado, ultimoEventoID: e.UltimoEventoID, ultimoEventoEm: e.UltimoEventoEm,
			fontes: map[string]mensagens.SyncStatus{},
		}
	}
	for _, s := range sinc {
		m.espaco(s.EspacoID).fontes[s.FonteID] = s.SyncStatus
	}
	m.parque = parque
}

// espaco devolve o espaço, criando-o DESCONHECIDO se ainda não existe. Chamado com o mutex bloqueado.
func (m *Memoria) espaco(id string) *espacoMem {
	e, ok := m.espacos[id]
	if !ok {
		e = &espacoMem{estado: mensagens.EspacoDesconhecido, fontes: map[string]mensagens.SyncStatus{}}
		m.espacos[id] = e
	}
	return e
}

// atual devolve o que o Decidir precisa: o estado do espaço e o do parque.
func (m *Memoria) atual(espacoID string) (EstadoAtual, Parque) {
	m.mu.Lock()
	defer m.mu.Unlock()
	atual := EstadoAtual{Estado: mensagens.EspacoDesconhecido}
	if e, ok := m.espacos[espacoID]; ok {
		atual = EstadoAtual{Estado: e.estado, UltimoEventoID: e.ultimoEventoID, UltimoEventoEm: e.ultimoEventoEm}
	}
	return atual, Parque{ID: m.parque.ParqueID, Ocupados: m.parque.Ocupados, Capacidade: m.parque.Capacidade}
}

// aplicar repete em memória o que o estado.registar_transicao fez no C9. Qualquer evento registado prova que a
// fonte está viva (SINCRONIZADO). Devolve se a mensagem do espaço mudou (estado ou sync_status).
func (m *Memoria) aplicar(ev mensagens.EventoValidado, d Decisao) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.espaco(ev.EspacoID)
	syncAntes := piorSync(e.fontes)
	e.fontes[ev.FonteID] = mensagens.SincSincronizado
	mudou := piorSync(e.fontes) != syncAntes
	if d.Aplicado && d.EstadoNovo != nil {
		id, em := ev.EventoID, ev.Timestamp
		e.ultimoEventoID, e.ultimoEventoEm = &id, &em
		if e.estado != *d.EstadoNovo {
			mudou = true
		}
		e.estado = *d.EstadoNovo
	}
	if d.Aplicado {
		m.parque.Ocupados += d.DeltaParque
	}
	return mudou
}

// mudarCapacidade acompanha uma alteração da capacidade do parque na topologia.
func (m *Memoria) mudarCapacidade(parque mensagens.EstadoParqueMsg) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.parque = parque
}

// mensagemEspaco é o que se publica em estado para um espaço.
func (m *Memoria) mensagemEspaco(id string, agora time.Time) mensagens.EstadoEspacoMsg {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg := mensagens.EstadoEspacoMsg{EspacoID: id, Estado: mensagens.EspacoDesconhecido, SyncStatus: mensagens.SincIndisponivel, AlteradoEm: agora}
	if e, ok := m.espacos[id]; ok {
		msg.Estado, msg.SyncStatus = e.estado, piorSync(e.fontes)
		msg.UltimoEventoID, msg.UltimoEventoEm = e.ultimoEventoID, e.ultimoEventoEm
	}
	return msg
}

// mensagemParque é o que se publica em estado para o parque.
func (m *Memoria) mensagemParque(agora time.Time) mensagens.EstadoParqueMsg {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.parque
	p.AlteradoEm = agora
	return p
}

// piorSync é o sync_status de um espaço: o pior das suas fontes. Sem fontes conhecidas, INDISPONIVEL (como o C9).
func piorSync(fontes map[string]mensagens.SyncStatus) mensagens.SyncStatus {
	if len(fontes) == 0 {
		return mensagens.SincIndisponivel
	}
	pior := mensagens.SincSincronizado
	for _, s := range fontes {
		switch {
		case s == mensagens.SincIndisponivel:
			return s
		case s == mensagens.SincDesatualizado:
			pior = s
		}
	}
	return pior
}
