package main

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"slices"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Tipos de falha, como aparecem nos contadores e no resumo.
const (
	falhaDuplicado          = "duplicado"
	falhaForaDeOrdem        = "fora_de_ordem"
	falhaInvalido           = "invalido"
	falhaSensorDesconhecido = "sensor_desconhecido"
	falhaFonte              = "falha_fonte"
)

// atrasoForaDeOrdem é o atraso mínimo dos casos "para fora da janela do C1" (a janela é de 3 s).
const atrasoForaDeOrdem = 3*time.Second + 500*time.Millisecond

// variantesInvalidas são os 4 tipos de evento corrompido, usados por rotação para cobrir todos.
const variantesInvalidas = 4

// aplicarFalhas injeta as falhas do cenário sobre o plano, depois da geração, com o mesmo RNG.
// Ordem: duplicados, fora de ordem, inválidos, falha de fonte. Os sensores desconhecidos já estão no plano e saem à
// hora certa e com o corpo intacto: adiantados ou corrompidos, o C1 recusava-os por outro motivo (TIMESTAMP_FUTURO).
func aplicarFalhas(p *Plano, f dadosref.Falhas, rng *rand.Rand) {
	base := len(p.Mensagens)

	// Duplicados: reenvio do mesmo corpo (mesmo evento_id) entre 100 e 800 ms depois.
	if f.DuplicadosPct > 0 {
		for i := 0; i < base; i++ {
			if rng.IntN(100) >= f.DuplicadosPct {
				continue
			}
			dup := p.Mensagens[i]
			dup.Seq = len(p.Mensagens)
			dup.Envio = dup.Envio.Add(time.Duration(100+rng.IntN(701)) * time.Millisecond)
			dup.Falhas = []string{falhaDuplicado}
			p.Mensagens = append(p.Mensagens, dup)
		}
	}

	// Fora de ordem: dois eventos consecutivos do mesmo espaço trocam a ordem de envio.
	if f.ForaDeOrdemPct > 0 {
		porEspaco := map[string][]int{}
		for i := 0; i < base; i++ {
			if temFalha(p.Mensagens[i], falhaSensorDesconhecido) {
				continue
			}
			esp := p.Mensagens[i].Evento.EspacoID
			porEspaco[esp] = append(porEspaco[esp], i)
		}
		for _, esp := range slices.Sorted(maps.Keys(porEspaco)) {
			idx := porEspaco[esp]
			for k := 0; k+1 < len(idx); {
				if rng.IntN(100) >= f.ForaDeOrdemPct {
					k++
					continue
				}
				a, b := &p.Mensagens[idx[k]], &p.Mensagens[idx[k+1]]
				if rng.IntN(2) == 0 {
					// Troca simples: o primeiro é enviado depois do segundo.
					a.Envio, b.Envio = b.Envio, a.Envio
				} else {
					// Atraso grande: o primeiro chega mais de 3 s depois do segundo, fora da janela do C1.
					a.Envio = b.Envio.Add(atrasoForaDeOrdem)
				}
				a.Falhas = append(a.Falhas, falhaForaDeOrdem)
				k += 2
			}
		}
	}

	// Inválidos: o evento é substituído por um corrompido; as 4 variantes rodam por ordem.
	if f.InvalidosPct > 0 {
		variante := 0
		for i := 0; i < base; i++ {
			if rng.IntN(100) >= f.InvalidosPct || temFalha(p.Mensagens[i], falhaSensorDesconhecido) {
				continue
			}
			corromper(&p.Mensagens[i], variante)
			variante = (variante + 1) % variantesInvalidas
			p.Mensagens[i].Falhas = append(p.Mensagens[i].Falhas, falhaInvalido)
		}
	}

	// Falha de fonte: a fonte não envia nada (nem heartbeats) a partir de "desde", pelo instante do evento.
	for _, ff := range f.FalhaFonte {
		corte := p.T0.Add(ff.Desde.T())
		var ficam []Mensagem
		for _, m := range p.Mensagens {
			if m.Evento.FonteID == ff.FonteID && !m.Evento.Timestamp.Before(corte) {
				p.Falhas[falhaFonte]++
				continue
			}
			ficam = append(ficam, m)
		}
		p.Mensagens = ficam
	}

	// Envio: ordem por instante de envio e, em empate, pela ordem de criação.
	sort.SliceStable(p.Mensagens, func(i, j int) bool {
		a, b := p.Mensagens[i], p.Mensagens[j]
		if !a.Envio.Equal(b.Envio) {
			return a.Envio.Before(b.Envio)
		}
		return a.Seq < b.Seq
	})

	// Contagem das falhas que continuam no plano (as de falha de fonte já foram contadas ao remover).
	for _, m := range p.Mensagens {
		for _, etiqueta := range m.Falhas {
			p.Falhas[etiqueta]++
		}
	}
}

// corromper troca o corpo por uma das 4 variantes de evento inválido.
//
//	0: campo em falta (sem fonte_id); 1: tipo_evento inválido; 2: timestamp 1 h no futuro; 3: JSON truncado.
func corromper(m *Mensagem, variante int) {
	switch variante {
	case 0:
		var mapa map[string]any
		if err := json.Unmarshal(m.Corpo, &mapa); err != nil {
			panic("corpo de evento válido não lê como mapa: " + err.Error())
		}
		delete(mapa, "fonte_id")
		m.Corpo, _ = json.Marshal(mapa)
	case 1:
		ev := m.Evento
		ev.TipoEvento = mensagens.TipoEvento("PASSAGEM")
		m.Corpo, _ = json.Marshal(ev)
	case 2:
		ev := m.Evento
		ev.Timestamp = ev.Timestamp.Add(time.Hour)
		m.Corpo, _ = json.Marshal(ev)
	case 3:
		m.Corpo = append([]byte(nil), m.Corpo[:len(m.Corpo)/2]...)
	}
}
