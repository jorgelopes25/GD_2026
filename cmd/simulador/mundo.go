package main

import (
	"slices"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// paraSempre é o fim de uma ocupação que não termina no cenário (ocupação inicial).
const paraSempre = 1000 * 24 * time.Hour

// Reserva é um período em que um espaço está ocupado. Os intervalos são meio-abertos: [inicio, fim).
type Reserva struct {
	Inicio time.Time
	Fim    time.Time
	// ViaturaID é "V-<servico_id>" quando a ocupação vem de um serviço, vazio na ocupação inicial e nos lugares aleatórios.
	ViaturaID string
}

// Mundo é o modelo físico do terminal: quem está em que espaço, em cada instante.
// Só o simulador o conhece; o C2 nunca o vê, só recebe os eventos que os sensores produziriam.
type Mundo struct {
	espacos  map[string]mensagens.Espaco
	ordem    []string // IDs dos espaços por ordem, para escolher "o primeiro compatível livre"
	reservas map[string][]Reserva
}

// NovoMundo cria o modelo a partir da topologia, sem ocupações.
func NovoMundo(t dadosref.Topologia) *Mundo {
	m := &Mundo{espacos: make(map[string]mensagens.Espaco, len(t.Espacos)), reservas: map[string][]Reserva{}}
	for _, e := range t.Espacos {
		m.espacos[e.EspacoID] = e
		m.ordem = append(m.ordem, e.EspacoID)
	}
	sort.Strings(m.ordem)
	return m
}

// Espaco devolve o espaço, ou falso se não existir.
func (m *Mundo) Espaco(id string) (mensagens.Espaco, bool) {
	e, ok := m.espacos[id]
	return e, ok
}

// Compativel diz se um espaço pode receber uma viatura: é cais ou lugar, está ATIVO, aceita o tipo
// e o comprimento cabe no espaço.
func (m *Mundo) Compativel(espacoID string, tipo mensagens.TipoViatura, comprimentoM float64) bool {
	e, ok := m.espacos[espacoID]
	if !ok || e.Tipo == mensagens.EspacoAcesso || e.EstadoOperacional != mensagens.OperacionalAtivo {
		return false
	}
	if e.ComprimentoMaxM != nil && comprimentoM > *e.ComprimentoMaxM {
		return false
	}
	for _, t := range e.TiposViatura {
		if t == tipo {
			return true
		}
	}
	return false
}

// Livre diz se o espaço não tem nenhuma reserva que se sobreponha a [inicio, fim).
func (m *Mundo) Livre(espacoID string, inicio, fim time.Time) bool {
	if !fim.After(inicio) {
		return false
	}
	for _, r := range m.reservas[espacoID] {
		if r.Inicio.Before(fim) && inicio.Before(r.Fim) {
			return false
		}
	}
	return true
}

// Reservar marca o espaço como ocupado em [inicio, fim). Não verifica a disponibilidade: quem chama usa Livre antes.
func (m *Mundo) Reservar(espacoID string, inicio, fim time.Time, viaturaID string) {
	m.reservas[espacoID] = append(m.reservas[espacoID], Reserva{Inicio: inicio, Fim: fim, ViaturaID: viaturaID})
}

// Escolher devolve o espaço para uma estadia em [inicio, fim): o preferido se for compatível e estiver livre,
// senão o primeiro compatível livre por ordem de ID. Devolve falso se não houver nenhum.
func (m *Mundo) Escolher(preferido string, tipo mensagens.TipoViatura, comprimentoM float64, inicio, fim time.Time) (string, bool) {
	if preferido != "" && m.Compativel(preferido, tipo, comprimentoM) && m.Livre(preferido, inicio, fim) {
		return preferido, true
	}
	for _, id := range m.ordem {
		if m.Compativel(id, tipo, comprimentoM) && m.Livre(id, inicio, fim) {
			return id, true
		}
	}
	return "", false
}

// EstadoEm devolve a reserva que ocupa o espaço no instante t, se houver.
func (m *Mundo) EstadoEm(espacoID string, t time.Time) (Reserva, bool) {
	for _, r := range m.reservas[espacoID] {
		if !t.Before(r.Inicio) && t.Before(r.Fim) {
			return r, true
		}
	}
	return Reserva{}, false
}

// Reservas devolve as reservas de um espaço (cópia), por ordem de início.
func (m *Mundo) Reservas(espacoID string) []Reserva {
	rs := append([]Reserva(nil), m.reservas[espacoID]...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Inicio.Before(rs[j].Inicio) })
	return rs
}

// IDsEspacos devolve os IDs de todos os espaços, ordenados.
func (m *Mundo) IDsEspacos() []string {
	return append([]string(nil), m.ordem...)
}

// Planeado é o uso previsto de um cais por um serviço da escala: o cais preferido, entre a chegada e a partida
// previstas.
type Planeado struct {
	ServicoID, EspacoID string
	Inicio, Fim         time.Time
}

// EscolherAlternativa modela o condutor que segue o painel quando o cais preferido está ocupado: o primeiro cais
// (por ID) equivalente ao preferido (mesmo tipo, zona, comprimento máximo e tipos de viatura), compatível, livre em
// [inicio, fim) e que nenhum outro serviço da escala tenha planeado nessa janela, com a margem do C4
// (alocacao.Margem). É a mesma preferência da realocação do C4, para o cais físico bater com o proposto.
func (m *Mundo) EscolherAlternativa(preferido, servico string, tipo mensagens.TipoViatura, comprimentoM float64, inicio, fim time.Time,
	planeados []Planeado) (string, bool) {
	orig, ok := m.espacos[preferido]
	if !ok {
		return "", false
	}
	for _, id := range m.ordem {
		if id == preferido || !equivalente(orig, m.espacos[id]) || !m.Compativel(id, tipo, comprimentoM) || !m.Livre(id, inicio, fim) {
			continue
		}
		if planeadoPorOutro(id, servico, inicio, fim, planeados) {
			continue
		}
		return id, true
	}
	return "", false
}

func planeadoPorOutro(espaco, servico string, inicio, fim time.Time, planeados []Planeado) bool {
	for _, p := range planeados {
		if p.EspacoID == espaco && p.ServicoID != servico &&
			p.Inicio.Add(-alocacao.Margem).Before(fim) && inicio.Before(p.Fim.Add(alocacao.Margem)) {
			return true
		}
	}
	return false
}

func equivalente(a, b mensagens.Espaco) bool {
	if a.Tipo != b.Tipo || a.Zona != b.Zona || len(a.TiposViatura) != len(b.TiposViatura) {
		return false
	}
	if (a.ComprimentoMaxM == nil) != (b.ComprimentoMaxM == nil) || (a.ComprimentoMaxM != nil && *a.ComprimentoMaxM != *b.ComprimentoMaxM) {
		return false
	}
	for _, t := range a.TiposViatura {
		if !slices.Contains(b.TiposViatura, t) {
			return false
		}
	}
	return true
}
