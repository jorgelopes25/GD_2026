package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	duracaoOmissao       = 4 * time.Hour
	multiplicadorMaximo  = 10.0
	atrasoMedioMaximo    = 2 * time.Hour
	atrasoMedioComProb   = 5 * time.Minute // quando só se indica a probabilidade
	duracaoMinimaCenario = time.Minute
)

// Duracao serializa como texto Go ("4h", "1h30m").
type Duracao time.Duration

// MarshalJSON escreve a duração em texto.
func (d Duracao) MarshalJSON() ([]byte, error) { return json.Marshal(time.Duration(d).String()) }

// UnmarshalJSON lê uma duração em texto.
func (d *Duracao) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("uma duração escreve-se como texto, ex. \"4h\"")
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duração inválida: %q (ex. 4h, 30m)", s)
	}
	*d = Duracao(v)
	return nil
}

// Parametros é o "e se" de um cenário, já com as omissões preenchidas.
type Parametros struct {
	Duracao               Duracao  `json:"duracao"`
	MultiplicadorChegadas float64  `json:"multiplicador_chegadas"`
	EspacosFechados       []string `json:"espacos_fechados"`
	AtrasoPartidaMedio    Duracao  `json:"atraso_partida_medio"`
	AtrasoPartidaProb     float64  `json:"atraso_partida_prob"`
}

// Neutros diz se o cenário serve de referência de comparação: as chegadas da escala, com todos os cais.
func (p Parametros) Neutros() bool {
	return p.MultiplicadorChegadas == 1 && len(p.EspacosFechados) == 0
}

// LerParametros lê e valida os parâmetros contra a fotografia. Um campo desconhecido é erro: um nome mal escrito
// daria uma simulação diferente da pedida, sem aviso.
func LerParametros(bruto json.RawMessage, f Fotografia) (Parametros, error) {
	var e struct {
		Duracao               *Duracao `json:"duracao"`
		MultiplicadorChegadas *float64 `json:"multiplicador_chegadas"`
		EspacosFechados       []string `json:"espacos_fechados"`
		AtrasoPartidaMedio    *Duracao `json:"atraso_partida_medio"`
		AtrasoPartidaProb     *float64 `json:"atraso_partida_prob"`
	}
	if len(bruto) > 0 && string(bruto) != "null" {
		dec := json.NewDecoder(bytes.NewReader(bruto))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil {
			return Parametros{}, fmt.Errorf("parametros: %w", err)
		}
	}
	p := Parametros{Duracao: Duracao(duracaoOmissao), MultiplicadorChegadas: 1, EspacosFechados: []string{}}
	if e.Duracao != nil {
		p.Duracao = *e.Duracao
	}
	if e.MultiplicadorChegadas != nil {
		p.MultiplicadorChegadas = *e.MultiplicadorChegadas
	}
	if e.AtrasoPartidaProb != nil {
		p.AtrasoPartidaProb = *e.AtrasoPartidaProb
	}
	switch {
	case e.AtrasoPartidaMedio != nil:
		p.AtrasoPartidaMedio = *e.AtrasoPartidaMedio
	case p.AtrasoPartidaProb > 0:
		p.AtrasoPartidaMedio = Duracao(atrasoMedioComProb)
	}
	if d := time.Duration(p.Duracao); d < duracaoMinimaCenario || d > horizonteFotografia {
		return Parametros{}, fmt.Errorf("duracao tem de estar entre 1m e 24h")
	}
	if !(p.MultiplicadorChegadas > 0 && p.MultiplicadorChegadas <= multiplicadorMaximo) {
		return Parametros{}, fmt.Errorf("multiplicador_chegadas tem de ser maior do que 0 e no máximo 10")
	}
	if !(p.AtrasoPartidaProb >= 0 && p.AtrasoPartidaProb <= 1) {
		return Parametros{}, fmt.Errorf("atraso_partida_prob tem de estar entre 0 e 1")
	}
	if d := time.Duration(p.AtrasoPartidaMedio); d < 0 || d > atrasoMedioMaximo {
		return Parametros{}, fmt.Errorf("atraso_partida_medio tem de estar entre 0 e 2h")
	}
	for _, id := range e.EspacosFechados {
		if !slices.ContainsFunc(f.Espacos, func(s mensagens.Espaco) bool { return s.EspacoID == id && s.Tipo == mensagens.EspacoCais }) {
			return Parametros{}, fmt.Errorf("espacos_fechados: %q não é um cais da referência", id)
		}
		p.EspacosFechados = append(p.EspacosFechados, id)
	}
	slices.Sort(p.EspacosFechados)
	p.EspacosFechados = slices.Compact(p.EspacosFechados)
	return p, nil
}
