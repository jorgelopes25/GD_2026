package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// projecao devolve todos os itens de um tipo de projeção, como lista JSON.
func (d *Dependencias) projecao(tipo string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		escreverDados(w, http.StatusOK, lista(d.Projecoes.Lista(tipo)))
	}
}

// projecaoFiltrada devolve os itens de um tipo cujo campo é o valor do parâmetro de query (ex.: ?estado=).
func (d *Dependencias) projecaoFiltrada(tipo, campo, parametro string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		itens := filtrarPorCampo(d.Projecoes.Lista(tipo), campo, r.URL.Query().Get(parametro))
		escreverDados(w, http.StatusOK, lista(itens))
	}
}

// estado devolve os espaços e os parques, para o mapa do Gestor.
func (d *Dependencias) estado(w http.ResponseWriter, r *http.Request) {
	corpo := map[string]any{
		"espacos": d.Projecoes.Lista("ESPACO"),
		"parques": d.Projecoes.Lista("PARQUE"),
	}
	b, _ := json.Marshal(corpo)
	escreverDados(w, http.StatusOK, b)
}

// condutor devolve a atribuição em vigor de um serviço: o que o condutor vê no seu ecrã. Não exige sessão, mas só
// mostra esse serviço. Em vigor = EM_CURSO ou ATIVA (nunca uma PROPOSTA ainda por decidir, nem a REALOCADA que ela
// substituiu); com várias, ganha EM_CURSO e depois o início previsto mais recente. Sem nenhuma, 404.
func (d *Dependencias) condutor(w http.ResponseWriter, r *http.Request) {
	servico := r.PathValue("servico_id")
	escolhida, ok := atribuicaoEmVigor(filtrarPorCampo(d.Projecoes.Lista("ATRIBUICAO"), "servico_id", servico))
	if !ok {
		escreverErro(w, http.StatusNotFound, "NAO_ENCONTRADO", "sem atribuição em vigor para o serviço "+servico)
		return
	}
	escreverDados(w, http.StatusOK, escolhida)
}

// atribuicaoEmVigor escolhe, entre as atribuições de um serviço, a que o condutor deve seguir.
func atribuicaoEmVigor(itens []json.RawMessage) (json.RawMessage, bool) {
	prioridade := map[string]int{"EM_CURSO": 2, "ATIVA": 1}
	var melhor json.RawMessage
	melhorPrio := 0
	var melhorInicio time.Time
	for _, it := range itens {
		var a struct {
			Estado         string    `json:"estado"`
			InicioPrevisto time.Time `json:"inicio_previsto"`
		}
		if json.Unmarshal(it, &a) != nil {
			continue
		}
		p := prioridade[a.Estado]
		if p == 0 {
			continue
		}
		if p > melhorPrio || (p == melhorPrio && a.InicioPrevisto.After(melhorInicio)) {
			melhor, melhorPrio, melhorInicio = it, p, a.InicioPrevisto
		}
	}
	return melhor, melhor != nil
}

// lista junta itens JSON numa lista JSON (nunca null).
func lista(itens []json.RawMessage) json.RawMessage {
	if itens == nil {
		itens = []json.RawMessage{}
	}
	b, _ := json.Marshal(itens)
	return b
}
