package main

import "math"

// Diferenca compara uma métrica do cenário B com a do cenário A (O4.2.2.c). Percentual é nulo quando A é zero.
type Diferenca struct {
	A          float64  `json:"a"`
	B          float64  `json:"b"`
	Absoluta   float64  `json:"absoluta"`
	Percentual *float64 `json:"percentual"`
}

// Comparar devolve a diferença de cada métrica que existe nos dois cenários.
func Comparar(a, b map[string]float64) map[string]Diferenca {
	r := map[string]Diferenca{}
	for nome, va := range a {
		vb, ok := b[nome]
		if !ok {
			continue
		}
		d := Diferenca{A: va, B: vb, Absoluta: arredondar2(vb - va)}
		if va != 0 {
			p := arredondar2(100 * (vb - va) / va)
			d.Percentual = &p
		}
		r[nome] = d
	}
	return r
}

// absolutas é a forma do contrato (ResultadoSimulacao.comparacao): métrica → diferença absoluta.
func absolutas(d map[string]Diferenca) map[string]float64 {
	r := make(map[string]float64, len(d))
	for nome, v := range d {
		r[nome] = v.Absoluta
	}
	return r
}

func arredondar2(v float64) float64 { return math.Round(v*100) / 100 }

// comparacaoDe compara o cenário com a sua referência neutra: outro cenário já executado sobre a mesma fotografia,
// com a mesma duração, multiplicador 1 e sem cais fechados. Havendo vários, conta o executado há menos tempo. Sem
// nenhum, ou se o próprio cenário for neutro, devolve nil.
func comparacaoDe(c Cenario, todos []Cenario) map[string]float64 {
	if c.Resultado == nil || c.Parametros.Neutros() {
		return nil
	}
	var neutro *Cenario
	for i := range todos {
		o := &todos[i]
		if o.CenarioID == c.CenarioID || o.Resultado == nil || o.ReferenciaID != c.ReferenciaID ||
			!o.Parametros.Neutros() || o.Parametros.Duracao != c.Parametros.Duracao {
			continue
		}
		if neutro == nil || o.Resultado.ResultadoID > neutro.Resultado.ResultadoID {
			neutro = o
		}
	}
	if neutro == nil {
		return nil
	}
	return absolutas(Comparar(neutro.Resultado.Metricas, c.Resultado.Metricas))
}
