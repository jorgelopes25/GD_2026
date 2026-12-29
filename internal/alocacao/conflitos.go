package alocacao

import (
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// MotivoOcupado é o motivo dos conflitos: o cais reservado está ocupado por outra viatura.
const MotivoOcupado = "ocupado"

// Conflito é uma atribuição ATIVA cujo cais está ocupado sem que a ocupação seja de uma reserva em curso.
type Conflito struct {
	Atribuicao Reserva
	EspacoID   string
	Motivo     string
}

// DetetarConflitos devolve as atribuições ATIVAS em conflito, por início previsto e depois por id.
//
// Uma atribuição ATIVA A no espaço E está em conflito se:
//   - A começa dentro do horizonte (A.Inicio <= agora+horizonte) e ainda não acabou (A.Fim > agora);
//   - E está OCUPADO agora;
//   - nenhuma atribuição EM_CURSO em E cobre agora (EM_CURSO com Fim >= agora). Ou seja: ocupação sem reserva,
//     ou reserva cujo prazo já passou (a viatura não saiu à hora prevista).
func DetetarConflitos(agora time.Time, horizonte time.Duration, reservas []Reserva, ocup map[string]bool) []Conflito {
	coberto := map[string]bool{}
	for _, r := range reservas {
		if r.Estado == mensagens.AtribuicaoEmCurso && !r.Fim.Before(agora) {
			coberto[r.EspacoID] = true
		}
	}
	limite := agora.Add(horizonte)
	var out []Conflito
	for _, r := range reservas {
		if r.Estado != mensagens.AtribuicaoAtiva || r.Inicio.After(limite) || !r.Fim.After(agora) {
			continue
		}
		if ocup[r.EspacoID] && !coberto[r.EspacoID] {
			out = append(out, Conflito{Atribuicao: r, EspacoID: r.EspacoID, Motivo: MotivoOcupado})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Atribuicao, out[j].Atribuicao
		if !a.Inicio.Equal(b.Inicio) {
			return a.Inicio.Before(b.Inicio)
		}
		return a.AtribuicaoID < b.AtribuicaoID
	})
	return out
}

// EscolherRealocacao escolhe o cais alternativo para uma atribuição em conflito no espaço original. Primeiro
// procura um cais equivalente ao original (mesma zona, mesmo comprimento máximo e mesmos tipos de viatura): o
// condutor vai para um cais igual e ao lado, e a reserva não fica num cais mais pequeno só porque a folga é menor.
// Sem nenhum equivalente, usa a regra normal (Escolher). O original fica sempre excluído.
func EscolherRealocacao(p Pedido, original string, espacos []Espaco, reservas []Reserva, ocup map[string]bool, agora time.Time,
	excluir map[string]bool) (string, bool) {
	excl := maps.Clone(excluir)
	if excl == nil {
		excl = map[string]bool{}
	}
	excl[original] = true
	p.Preferido = ""
	var orig *Espaco
	for i := range espacos {
		if espacos[i].ID == original {
			orig = &espacos[i]
		}
	}
	if orig != nil {
		var iguais []Espaco
		for _, e := range espacos {
			if e.ID != original && equivalente(*orig, e) {
				iguais = append(iguais, e)
			}
		}
		if id, ok := Escolher(p, iguais, reservas, ocup, agora, excl); ok {
			return id, true
		}
	}
	return Escolher(p, espacos, reservas, ocup, agora, excl)
}

func equivalente(a, b Espaco) bool {
	if a.Tipo != b.Tipo || a.Zona != b.Zona || a.ComprimentoMax != b.ComprimentoMax || len(a.Tipos) != len(b.Tipos) {
		return false
	}
	for _, t := range a.Tipos {
		if !slices.Contains(b.Tipos, t) {
			return false
		}
	}
	return true
}
