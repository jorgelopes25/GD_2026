package main

import (
	"encoding/json"
	"net/http"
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

// condutor devolve a atribuição de um serviço: o que o condutor vê no seu ecrã. Não exige sessão, mas só mostra
// esse serviço. Sem atribuição, 404.
func (d *Dependencias) condutor(w http.ResponseWriter, r *http.Request) {
	servico := r.PathValue("servico_id")
	itens := filtrarPorCampo(d.Projecoes.Lista("ATRIBUICAO"), "servico_id", servico)
	if len(itens) == 0 {
		escreverErro(w, http.StatusNotFound, "NAO_ENCONTRADO", "sem atribuição para o serviço "+servico)
		return
	}
	escreverDados(w, http.StatusOK, itens[0])
}

// lista junta itens JSON numa lista JSON (nunca null).
func lista(itens []json.RawMessage) json.RawMessage {
	if itens == nil {
		itens = []json.RawMessage{}
	}
	b, _ := json.Marshal(itens)
	return b
}
