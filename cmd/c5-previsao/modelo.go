package main

import (
	"math"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Entrada é tudo o que o modelo precisa, copiado da memória do serviço no início de cada ciclo.
type Entrada struct {
	Agora      time.Time
	Capacidade int             // n.º de cais ATIVOS
	Ocupados   map[string]bool // cais ocupados agora
	Escalas    []mensagens.Escala
	// Presentes: servico_id → cais, para os serviços já presentes (atribuições EM_CURSO). Vazio quando não se
	// sabe; nesse caso, um serviço conta como presente se chegada ≤ agora < partida.
	Presentes map[string]string
}

// Prever estima a ocupação dos cais em cada horizonte (ver docs/modelo_previsao.md):
//
//	prevista = ocupados_agora + chegadas − partidas, limitada a [0, Capacidade]
//
// chegadas: serviços que chegam em ]agora, agora+h]; partidas: serviços presentes que partem em ]agora, agora+h],
// mais os que chegam e partem dentro do horizonte (entram e saem: não ficam a ocupar). taxa = prevista/Capacidade;
// risco_saturacao = taxa ≥ limiar. Os pontos saem por horizonte crescente. Sem cais ativos não há previsão (nil).
func Prever(e Entrada, horizontes []time.Duration, limiar float64) []mensagens.PontoPrevisao {
	if e.Capacidade < 1 {
		return nil
	}
	hs := append([]time.Duration(nil), horizontes...)
	sort.Slice(hs, func(i, j int) bool { return hs[i] < hs[j] })

	ocupadosAgora := 0
	for _, ocupado := range e.Ocupados {
		if ocupado {
			ocupadosAgora++
		}
	}
	saber := len(e.Presentes) > 0

	pontos := make([]mensagens.PontoPrevisao, 0, len(hs))
	for _, h := range hs {
		if h <= 0 {
			continue
		}
		fim := e.Agora.Add(h)
		chegadas, partidas := 0, 0
		for _, s := range e.Escalas {
			presente := presenteAgora(s, e.Agora, e.Presentes, saber)
			chega := dentro(s.ChegadaPrevista, e.Agora, fim) && !presente
			parte := dentro(s.PartidaPrevista, e.Agora, fim)
			if chega {
				chegadas++
			}
			if parte && (presente || chega) {
				partidas++
			}
		}
		prevista := min(max(ocupadosAgora+chegadas-partidas, 0), e.Capacidade)
		taxa := arredondar(float64(prevista) / float64(e.Capacidade))
		pontos = append(pontos, mensagens.PontoPrevisao{
			HorizonteMin: int(h / time.Minute), OcupacaoPrevista: prevista, Capacidade: e.Capacidade,
			Taxa: taxa, RiscoSaturacao: taxa >= limiar,
		})
	}
	return pontos
}

// presenteAgora diz se o serviço já está no terminal: pelas atribuições, se se sabem; senão, pela escala.
func presenteAgora(s mensagens.Escala, agora time.Time, presentes map[string]string, saber bool) bool {
	if saber {
		_, ok := presentes[s.ServicoID]
		return ok
	}
	return !s.ChegadaPrevista.After(agora) && agora.Before(s.PartidaPrevista)
}

// dentro: t em ]inicio, fim].
func dentro(t, inicio, fim time.Time) bool {
	return t.After(inicio) && !t.After(fim)
}

// arredondar a 4 casas, para a taxa sair legível no JSON (0.5833 e não 0.5833333333333334).
func arredondar(x float64) float64 {
	return math.Round(x*10000) / 10000
}
