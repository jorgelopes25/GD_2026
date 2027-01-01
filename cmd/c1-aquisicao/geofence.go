package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// posicoesParaMudar é quantas posições seguidas do outro lado são precisas para mudar de zona (histerese).
const posicoesParaMudar = 3

// epsilon é a tolerância para considerar um ponto em cima de uma aresta.
const epsilon = 1e-12

// Poligono é a área do terminal: uma lista de pontos (latitude, longitude), fechada automaticamente.
type Poligono [][2]float64

// lerGeofence lê o polígono de um ficheiro JSON {"poligono": [[lat, lon], ...]}. Precisa de pelo menos 3 pontos.
func lerGeofence(caminho string) (Poligono, error) {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return nil, fmt.Errorf("ler geofence: %w", err)
	}
	var f struct {
		Poligono [][]float64 `json:"poligono"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("geofence %s: %w", caminho, err)
	}
	if len(f.Poligono) < 3 {
		return nil, errors.New("geofence: o polígono precisa de pelo menos 3 pontos")
	}
	p := make(Poligono, 0, len(f.Poligono))
	for _, par := range f.Poligono {
		if len(par) != 2 {
			return nil, errors.New("geofence: cada ponto é [latitude, longitude]")
		}
		p = append(p, [2]float64{par[0], par[1]})
	}
	return p, nil
}

// Contem diz se o ponto está dentro do polígono (ray casting). Os pontos em cima da fronteira contam como dentro.
// Usa longitude como x e latitude como y.
func (p Poligono) Contem(lat, lon float64) bool {
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		if emSegmento(lat, lon, a, b) {
			return true
		}
	}
	dentro := false
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		// Uma semirreta horizontal para a direita cruza a aresta a-b?
		if (a[0] > lat) != (b[0] > lat) {
			xCruzamento := a[1] + (lat-a[0])*(b[1]-a[1])/(b[0]-a[0])
			if lon < xCruzamento {
				dentro = !dentro
			}
		}
	}
	return dentro
}

// emSegmento diz se o ponto (lat, lon) está no segmento a-b (incluindo as extremidades).
func emSegmento(lat, lon float64, a, b [2]float64) bool {
	cruz := (b[0]-a[0])*(lon-a[1]) - (b[1]-a[1])*(lat-a[0])
	if math.Abs(cruz) > epsilon {
		return false
	}
	return lat >= math.Min(a[0], b[0])-epsilon && lat <= math.Max(a[0], b[0])+epsilon &&
		lon >= math.Min(a[1], b[1])-epsilon && lon <= math.Max(a[1], b[1])+epsilon
}

// Zona é o lado do polígono em que um telemóvel está para a histerese.
type zona int

const (
	zonaDesconhecida zona = iota
	zonaDentro
	zonaFora
)

// Histerese decide quando um telemóvel entrou ou saiu. Só muda de zona depois de posicoesParaMudar posições
// seguidas do outro lado. A primeira posição fixa a zona sem gerar evento: o sistema não sabe de onde veio.
type Histerese struct {
	zona     zona
	contagem int // posições seguidas do lado oposto ao da zona atual
}

// Observar regista uma posição (dentro ou fora do polígono). Devolve ENTRADA ou SAIDA quando muda de zona,
// e a string vazia caso contrário.
func (h *Histerese) Observar(dentro bool) mensagens.TipoEvento {
	lado := zonaFora
	if dentro {
		lado = zonaDentro
	}
	if h.zona == zonaDesconhecida {
		h.zona = lado
		return ""
	}
	if lado == h.zona {
		h.contagem = 0
		return ""
	}
	h.contagem++
	if h.contagem < posicoesParaMudar {
		return ""
	}
	h.zona = lado
	h.contagem = 0
	if dentro {
		return mensagens.EventoEntrada
	}
	return mensagens.EventoSaida
}
