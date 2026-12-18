package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Janela por omissão de GET /escalas: de uma hora atrás a 24 h à frente.
const (
	janelaAtras   = time.Hour
	janelaAFrente = 24 * time.Hour
)

// servicoEscala é um serviço na resposta de GET /escalas. É o formato HTTP do sistema de escalas, não uma mensagem Kafka.
type servicoEscala struct {
	ServicoID       string    `json:"servico_id"`
	ViaturaID       string    `json:"viatura_id"`
	TipoViatura     string    `json:"tipo_viatura"`
	ComprimentoM    float64   `json:"comprimento_m"`
	EspacoPreferido *string   `json:"espaco_preferido"`
	ChegadaPrevista time.Time `json:"chegada_prevista"`
	PartidaPrevista time.Time `json:"partida_prevista"`
}

// respostaEscalas é o corpo de GET /escalas.
type respostaEscalas struct {
	GeradoEm time.Time       `json:"gerado_em"`
	Servicos []servicoEscala `json:"servicos"`
}

// novoMuxEscalas serve GET /escalas (a escala prevista, sem atrasos) e GET /estado (contadores do envio).
// A parte de indisponibilidade e de controlo manual fica para a tarefa T09.
func novoMuxEscalas(p *Plano, rel relogio.Relogio, cont *Contadores) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /escalas", func(w http.ResponseWriter, r *http.Request) {
		agora := rel.Agora()
		desde, ate := agora.Add(-janelaAtras), agora.Add(janelaAFrente)
		var err error
		if v := r.URL.Query().Get("desde"); v != "" {
			if desde, err = time.Parse(time.RFC3339, v); err != nil {
				http.Error(w, "desde: RFC 3339 esperado", http.StatusBadRequest)
				return
			}
		}
		if v := r.URL.Query().Get("ate"); v != "" {
			if ate, err = time.Parse(time.RFC3339, v); err != nil {
				http.Error(w, "ate: RFC 3339 esperado", http.StatusBadRequest)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(escalaEntre(p, agora, desde, ate))
	})
	mux.HandleFunc("GET /estado", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(cont.Instantaneo())
	})
	return mux
}

// escalaEntre devolve os serviços com chegada em [desde, ate), por chegada e depois por ID.
// A partida é a prevista, sem o atraso: o atraso é o que o mundo faz e o gémeo não sabe.
func escalaEntre(p *Plano, geradoEm, desde, ate time.Time) respostaEscalas {
	resp := respostaEscalas{GeradoEm: geradoEm, Servicos: []servicoEscala{}}
	for _, s := range p.Servicos {
		if s.ChegadaPrevista.Before(desde) || !s.ChegadaPrevista.Before(ate) {
			continue
		}
		e := servicoEscala{ServicoID: s.ServicoID, ViaturaID: "V-" + s.ServicoID, TipoViatura: string(s.TipoViatura),
			ComprimentoM: s.ComprimentoM, ChegadaPrevista: s.ChegadaPrevista, PartidaPrevista: s.PartidaPrevista}
		if s.EspacoPreferido != "" {
			ep := s.EspacoPreferido
			e.EspacoPreferido = &ep
		}
		resp.Servicos = append(resp.Servicos, e)
	}
	sort.SliceStable(resp.Servicos, func(i, j int) bool {
		a, b := resp.Servicos[i], resp.Servicos[j]
		if !a.ChegadaPrevista.Equal(b.ChegadaPrevista) {
			return a.ChegadaPrevista.Before(b.ChegadaPrevista)
		}
		return a.ServicoID < b.ServicoID
	})
	return resp
}
