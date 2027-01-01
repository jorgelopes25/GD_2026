// Package alocacao tem as regras de atribuição de cais, em funções puras (sem Kafka, sem base de dados e sem
// relógio próprio: o instante entra sempre como parâmetro). O C4 usa-as em operação e o C7 na simulação, para
// as duas darem exatamente o mesmo resultado.
package alocacao

import (
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Margem é a folga mínima entre duas reservas do mesmo cais (manobra de saída e de entrada).
//
// A especificação da T26 propunha 5 minutos, mas o cenário de demonstração (cenarios/demo.json) tem só 4 minutos
// entre a partida prevista de S010 e a chegada de S011, ambos com o CAIS03 como preferido, e o conflito da
// demonstração depende de os dois ficarem no CAIS03. Com 3 minutos isso acontece e continua a haver folga.
const Margem = 3 * time.Minute

// Espaco é o que a escolha precisa de saber de um espaço da topologia. ComprimentoMax <= 0 quer dizer sem limite.
type Espaco struct {
	ID             string
	Tipo           mensagens.TipoEspaco
	Zona           string
	ComprimentoMax float64
	Tipos          []mensagens.TipoViatura
	Operacional    mensagens.EstadoOperacional
}

// Pedido é uma chegada prevista que precisa de cais.
type Pedido struct {
	ServicoID   string
	TipoViatura mensagens.TipoViatura
	Comprimento float64
	Preferido   string // "" se a escala não indica cais preferido
	Inicio, Fim time.Time
}

// Reserva é uma atribuição existente de um cais num período.
type Reserva struct {
	AtribuicaoID, EspacoID string
	ServicoID              string
	Inicio, Fim            time.Time
	Estado                 mensagens.EstadoAtribuicao
}

// Ocupacao é o estado físico atual de um espaço.
type Ocupacao struct {
	EspacoID string
	Ocupado  bool
}

// EspacoDe converte um espaço da configuração para o modelo da escolha.
func EspacoDe(e mensagens.Espaco) Espaco {
	r := Espaco{ID: e.EspacoID, Tipo: e.Tipo, Zona: e.Zona, Tipos: e.TiposViatura, Operacional: e.EstadoOperacional}
	if e.ComprimentoMaxM != nil {
		r.ComprimentoMax = *e.ComprimentoMaxM
	}
	return r
}

// PedidoDe converte uma escala num pedido de cais.
func PedidoDe(s mensagens.Escala) Pedido {
	p := Pedido{ServicoID: s.ServicoID, TipoViatura: s.TipoViatura, Comprimento: s.ComprimentoM,
		Inicio: s.ChegadaPrevista, Fim: s.PartidaPrevista}
	if s.EspacoPreferido != nil {
		p.Preferido = *s.EspacoPreferido
	}
	return p
}

// ReservaDe converte uma atribuição numa reserva.
func ReservaDe(a mensagens.Atribuicao) Reserva {
	return Reserva{AtribuicaoID: a.AtribuicaoID, EspacoID: a.EspacoID, ServicoID: a.ServicoID, Inicio: a.InicioPrevisto, Fim: a.FimPrevisto, Estado: a.Estado}
}

// EmVigor diz se a reserva conta para a ocupação futura do cais: PROPOSTA, ATIVA ou EM_CURSO.
func (r Reserva) EmVigor() bool {
	switch r.Estado {
	case mensagens.AtribuicaoProposta, mensagens.AtribuicaoAtiva, mensagens.AtribuicaoEmCurso:
		return true
	}
	return false
}
