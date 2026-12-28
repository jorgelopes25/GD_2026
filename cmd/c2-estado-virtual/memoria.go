package main

import (
	"sort"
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
	fontes         map[string]*fonteMem
}

// fonteMem é a sincronização de uma fonte num espaço, como em sincronizacao_fonte.
type fonteMem struct {
	status mensagens.SyncStatus
	ultimo time.Time // último evento da fonte (carimbo do evento); para as semeadas, o instante em que apareceram
	// semeada: fonte da topologia que ainda não enviou nada e não tem linha no C9. Sobrevive a um recarregar.
	semeada bool
}

// sincFonte é uma linha da vista que o vigilante percorre.
type sincFonte struct {
	espacoID, fonteID string
	status            mensagens.SyncStatus
	ultimo            time.Time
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

// carregar substitui tudo pelo que veio do C9. Uma fonte sem último evento no C9 conta desde agora. As fontes
// semeadas (sem linha no C9) mantêm-se, para um recarregar não lhes renovar o prazo.
func (m *Memoria) carregar(espacos []mensagens.EstadoEspacoMsg, sinc []acessobd.Sincronizacao, parque mensagens.EstadoParqueMsg, agora time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	antigos := m.espacos
	m.espacos = map[string]*espacoMem{}
	for _, e := range espacos {
		m.espacos[e.EspacoID] = &espacoMem{
			estado: e.Estado, ultimoEventoID: e.UltimoEventoID, ultimoEventoEm: e.UltimoEventoEm,
			fontes: map[string]*fonteMem{},
		}
	}
	for _, s := range sinc {
		f := &fonteMem{status: s.SyncStatus, ultimo: agora}
		if s.UltimoEventoEm != nil {
			f.ultimo = *s.UltimoEventoEm
		}
		m.espaco(s.EspacoID).fontes[s.FonteID] = f
	}
	for espacoID, e := range antigos {
		for fonteID, f := range e.fontes {
			if _, existe := m.espaco(espacoID).fontes[fonteID]; f.semeada && !existe {
				m.espaco(espacoID).fontes[fonteID] = f
			}
		}
	}
	m.parque = parque
}

// semear dá às fontes vigiadas que ainda não têm registo o prazo completo, a contar de agora.
func (m *Memoria) semear(fontes []mensagens.Fonte, agora time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range fontes {
		e := m.espaco(f.EspacoID)
		if _, existe := e.fontes[f.FonteID]; !existe {
			e.fontes[f.FonteID] = &fonteMem{status: mensagens.SincSincronizado, ultimo: agora, semeada: true}
		}
	}
}

// sincronizacoes devolve uma cópia da sincronização de todas as fontes, ordenada por espaço e fonte.
func (m *Memoria) sincronizacoes() []sincFonte {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []sincFonte
	for espacoID, e := range m.espacos {
		for fonteID, f := range e.fontes {
			out = append(out, sincFonte{espacoID: espacoID, fonteID: fonteID, status: f.status, ultimo: f.ultimo})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].espacoID != out[j].espacoID {
			return out[i].espacoID < out[j].espacoID
		}
		return out[i].fonteID < out[j].fonteID
	})
	return out
}

// mudarSync muda a sincronização de uma fonte (depois de gravada no C9). Devolve se o sync_status do espaço mudou.
func (m *Memoria) mudarSync(espacoID, fonteID string, status mensagens.SyncStatus) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.espaco(espacoID)
	antes := piorSync(e.fontes)
	f, existe := e.fontes[fonteID]
	if !existe {
		f = &fonteMem{}
		e.fontes[fonteID] = f
	}
	f.status, f.semeada = status, false
	return piorSync(e.fontes) != antes
}

// espaco devolve o espaço, criando-o DESCONHECIDO se ainda não existe. Chamado com o mutex bloqueado.
func (m *Memoria) espaco(id string) *espacoMem {
	e, ok := m.espacos[id]
	if !ok {
		e = &espacoMem{estado: mensagens.EspacoDesconhecido, fontes: map[string]*fonteMem{}}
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
	f, existe := e.fontes[ev.FonteID]
	if !existe {
		f = &fonteMem{ultimo: ev.Timestamp}
		e.fontes[ev.FonteID] = f
	}
	// O último evento nunca anda para trás (um evento fora de sequência não renova o prazo); numa fonte semeada,
	// o instante semeado não era de um evento e é substituído.
	if f.semeada || f.ultimo.Before(ev.Timestamp) {
		f.ultimo = ev.Timestamp
	}
	f.status, f.semeada = mensagens.SincSincronizado, false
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
func piorSync(fontes map[string]*fonteMem) mensagens.SyncStatus {
	if len(fontes) == 0 {
		return mensagens.SincIndisponivel
	}
	pior := mensagens.SincSincronizado
	for _, f := range fontes {
		if gravidade(f.status) > gravidade(pior) {
			pior = f.status
		}
	}
	return pior
}

// gravidade ordena os estados de sincronização: INDISPONIVEL > DESATUALIZADO > SINCRONIZADO.
func gravidade(s mensagens.SyncStatus) int {
	switch s {
	case mensagens.SincIndisponivel:
		return 2
	case mensagens.SincDesatualizado:
		return 1
	}
	return 0
}
