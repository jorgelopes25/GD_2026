package main

import (
	"math"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Nomes, âmbitos e unidades dos indicadores de utilização (T31).
const (
	IndTaxaOcupacao    = "taxa_ocupacao"
	IndPermanencia     = "tempo_medio_permanencia"
	IndEntradas        = "entradas"
	IndSaidas          = "saidas"
	IndAtribuicoes     = "atribuicoes"
	IndRealocacoes     = "realocacoes"
	IndAnomalias       = "anomalias"
	AmbitoTerminal     = "TERMINAL"
	unidadePct         = "%"
	unidadeMin         = "min"
	unidadeViaturas    = "viaturas"
	unidadeN           = "n"
	maxFontesAnomalias = 10 // só as 10 fontes com mais anomalias têm indicador próprio
)

// chaveInd identifica um indicador no cálculo: o mesmo nome e âmbito nas duas janelas.
type chaveInd struct{ nome, ambito string }

// valorInd é um valor calculado e a sua unidade.
type valorInd struct {
	valor   float64
	unidade string
}

// Calcular devolve os indicadores da janela [fim − janela, fim), cada um com o valor da janela imediatamente
// anterior e a variação. A variação é nula quando o valor anterior é zero ou não existe.
//
// Só a janela atual decide que indicadores existem: um âmbito que só tinha dados na janela anterior (uma fonte
// que deixou de dar anomalias, por exemplo) não aparece. Sem valor na janela anterior, uma contagem vale 0 e as
// outras (taxa sem espaços, permanência sem saídas) ficam sem valor anterior.
func Calcular(d Dados, fim time.Time, janela time.Duration, calculadoEm time.Time) []mensagens.Indicador {
	fim = fim.UTC()
	inicio := fim.Add(-janela)
	atual := valores(d, inicio, fim)
	anterior := valores(d, inicio.Add(-janela), inicio)

	chaves := make([]chaveInd, 0, len(atual))
	for k := range atual {
		chaves = append(chaves, k)
	}
	sort.Slice(chaves, func(a, b int) bool {
		if chaves[a].nome != chaves[b].nome {
			return chaves[a].nome < chaves[b].nome
		}
		return chaves[a].ambito < chaves[b].ambito
	})

	out := make([]mensagens.Indicador, 0, len(chaves))
	for _, k := range chaves {
		v := atual[k]
		ind := mensagens.Indicador{Nome: k.nome, Ambito: k.ambito, Valor: v.valor, Unidade: v.unidade,
			PeriodoInicio: inicio, PeriodoFim: fim, CalculadoEm: calculadoEm.UTC().Truncate(time.Millisecond)}
		ant, ok := anterior[k]
		if !ok && (v.unidade == unidadeN || v.unidade == unidadeViaturas) {
			ant, ok = valorInd{0, v.unidade}, true // uma contagem sem nada na janela anterior é 0 (ex.: fonte nova)
		}
		if ok {
			a := ant.valor
			ind.ValorAnterior = &a
			if a != 0 {
				variacao := arredondar((v.valor - a) / a * 100)
				ind.VariacaoPct = &variacao
			}
		}
		out = append(out, ind)
	}
	return out
}

// valores calcula todos os indicadores de uma janela [inicio, fim).
func valores(d Dados, inicio, fim time.Time) map[chaveInd]valorInd {
	out := map[chaveInd]valorInd{}
	guardar := func(nome, ambito string, valor float64, unidade string) {
		out[chaveInd{nome, ambito}] = valorInd{arredondar(valor), unidade}
	}

	// Taxa de ocupação: tempo ocupado / (n.º de espaços × duração), por grupo de espaços.
	duracao := fim.Sub(inicio)
	type grupo struct {
		n       int
		ocupado time.Duration
	}
	grupos := map[string]*grupo{}
	somar := func(ambito string, ocupado time.Duration) {
		g := grupos[ambito]
		if g == nil {
			g = &grupo{}
			grupos[ambito] = g
		}
		g.n++
		g.ocupado += ocupado
	}
	// Permanência: durações OCUPADO→LIVRE que terminam na janela, por tipo de espaço.
	type media struct {
		soma time.Duration
		n    int
	}
	permanencias := map[mensagens.TipoEspaco]*media{}

	for id, e := range d.Espacos {
		ocupado := tempoOcupado(d.Ocupacao[id], inicio, fim)
		somar(AmbitoTerminal, ocupado)
		somar("TIPO:"+string(e.Tipo), ocupado)
		if e.Zona != "" {
			somar("ZONA:"+e.Zona, ocupado)
		}
		if e.Tipo == mensagens.EspacoCais {
			somar("ESPACO:"+id, ocupado)
		}
		for _, iv := range d.Ocupacao[id] {
			if !iv.Libertado || !iv.InicioConhecido || iv.Fim == nil || iv.Fim.Before(inicio) || !iv.Fim.Before(fim) {
				continue
			}
			m := permanencias[e.Tipo]
			if m == nil {
				m = &media{}
				permanencias[e.Tipo] = m
			}
			m.soma += iv.Fim.Sub(iv.Inicio)
			m.n++
		}
	}
	if duracao > 0 {
		for ambito, g := range grupos {
			guardar(IndTaxaOcupacao, ambito, 100*g.ocupado.Seconds()/(float64(g.n)*duracao.Seconds()), unidadePct)
		}
	}
	for tipo, m := range permanencias {
		guardar(IndPermanencia, "TIPO:"+string(tipo), m.soma.Minutes()/float64(m.n), unidadeMin)
	}

	// Contagens do terminal.
	guardar(IndEntradas, AmbitoTerminal, float64(contar(d.Entradas, inicio, fim)), unidadeViaturas)
	guardar(IndSaidas, AmbitoTerminal, float64(contar(d.Saidas, inicio, fim)), unidadeViaturas)
	guardar(IndAtribuicoes, AmbitoTerminal, float64(contar(d.Atribuicoes, inicio, fim)), unidadeN)
	guardar(IndRealocacoes, AmbitoTerminal, float64(contar(d.Realocacoes, inicio, fim)), unidadeN)

	// Anomalias: total e as fontes com mais anomalias (desempate pelo identificador, para ser estável).
	total := 0
	porFonte := map[string]int{}
	for _, a := range d.Anomalias {
		if dentro(a.Em, inicio, fim) {
			total++
			if a.FonteID != "" {
				porFonte[a.FonteID]++
			}
		}
	}
	guardar(IndAnomalias, AmbitoTerminal, float64(total), unidadeN)
	fontes := make([]string, 0, len(porFonte))
	for f := range porFonte {
		fontes = append(fontes, f)
	}
	sort.Slice(fontes, func(a, b int) bool {
		if porFonte[fontes[a]] != porFonte[fontes[b]] {
			return porFonte[fontes[a]] > porFonte[fontes[b]]
		}
		return fontes[a] < fontes[b]
	})
	if len(fontes) > maxFontesAnomalias {
		fontes = fontes[:maxFontesAnomalias]
	}
	for _, f := range fontes {
		guardar(IndAnomalias, "FONTE:"+f, float64(porFonte[f]), unidadeN)
	}
	return out
}

// tempoOcupado soma a parte de cada intervalo que cai em [inicio, fim). Um intervalo aberto conta até fim.
func tempoOcupado(ivs []Intervalo, inicio, fim time.Time) time.Duration {
	var total time.Duration
	for _, iv := range ivs {
		a, b := iv.Inicio, fim
		if iv.Fim != nil && iv.Fim.Before(b) {
			b = *iv.Fim
		}
		if a.Before(inicio) {
			a = inicio
		}
		if b.After(a) {
			total += b.Sub(a)
		}
	}
	return total
}

func contar(ts []time.Time, inicio, fim time.Time) int {
	n := 0
	for _, t := range ts {
		if dentro(t, inicio, fim) {
			n++
		}
	}
	return n
}

func dentro(t, inicio, fim time.Time) bool { return !t.Before(inicio) && t.Before(fim) }

// arredondar deixa 2 casas decimais (a coluna guarda 4; 2 chegam para percentagens e minutos).
func arredondar(v float64) float64 { return math.Round(v*100) / 100 }
