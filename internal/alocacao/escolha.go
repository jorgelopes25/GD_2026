package alocacao

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Compativel diz se o espaço pode receber o pedido: é um CAIS ATIVO, aceita o tipo de viatura e a viatura cabe.
func Compativel(e Espaco, p Pedido) bool {
	if e.Tipo != mensagens.EspacoCais || e.Operacional != mensagens.OperacionalAtivo {
		return false
	}
	if !slices.Contains(e.Tipos, p.TipoViatura) {
		return false
	}
	return e.ComprimentoMax <= 0 || p.Comprimento <= e.ComprimentoMax
}

// Livre diz se o espaço está disponível para o período do pedido:
//   - nenhuma reserva em vigor (PROPOSTA, ATIVA, EM_CURSO) nesse espaço se sobrepõe a [Inicio-Margem, Fim+Margem];
//   - se a chegada é para já (Inicio <= agora+Margem), o espaço não pode estar ocupado agora.
func Livre(e Espaco, p Pedido, reservas []Reserva, agora time.Time, ocup map[string]bool) bool {
	de, ate := p.Inicio.Add(-Margem), p.Fim.Add(Margem)
	for _, r := range reservas {
		if r.EspacoID != e.ID || !r.EmVigor() {
			continue
		}
		if r.Inicio.Before(ate) && r.Fim.After(de) {
			return false
		}
	}
	if !p.Inicio.After(agora.Add(Margem)) && ocup[e.ID] {
		return false
	}
	return true
}

// Escolher devolve o espaço para o pedido:
//  1. o preferido, se existir, for compatível, estiver livre e não estiver excluído;
//  2. senão, entre os compatíveis e livres não excluídos, o de menor folga (ComprimentoMax - Comprimento; sem
//     limite conta como folga infinita); em empate, o de menor ID.
//
// Sem nenhum, ok é falso. O resultado não depende da ordem das listas recebidas.
func Escolher(p Pedido, espacos []Espaco, reservas []Reserva, ocup map[string]bool, agora time.Time, excluir map[string]bool) (string, bool) {
	ordenados := slices.Clone(espacos)
	sort.Slice(ordenados, func(i, j int) bool { return ordenados[i].ID < ordenados[j].ID })

	serve := func(e Espaco) bool {
		return !excluir[e.ID] && Compativel(e, p) && Livre(e, p, reservas, agora, ocup)
	}
	if p.Preferido != "" {
		for _, e := range ordenados {
			if e.ID == p.Preferido && serve(e) {
				return e.ID, true
			}
		}
	}
	melhor, melhorFolga := "", math.Inf(1)
	encontrou := false
	for _, e := range ordenados {
		if !serve(e) {
			continue
		}
		folga := math.Inf(1)
		if e.ComprimentoMax > 0 {
			folga = e.ComprimentoMax - p.Comprimento
		}
		// Estritamente menor: em empate fica o primeiro, que é o de menor ID (lista ordenada).
		if !encontrou || folga < melhorFolga {
			melhor, melhorFolga, encontrou = e.ID, folga, true
		}
	}
	return melhor, encontrou
}
