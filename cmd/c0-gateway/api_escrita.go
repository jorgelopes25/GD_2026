package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// tiposTopologia liga o {tipo} do caminho ao tipo de elemento do C3 e ao nome do campo de identificação.
var tiposTopologia = map[string]struct {
	elemento string // TipoElemento no comando remover
	campoId  string // campo do identificador no JSON do elemento
}{
	"espaco":  {"ESPACO", "espaco_id"},
	"fonte":   {"FONTE", "fonte_id"},
	"atuador": {"ATUADOR", "atuador_id"},
	"parque":  {"PARQUE", "parque_id"},
}

// gravarElemento: POST /api/topologia/{tipo} cria um elemento (versão esperada 0).
func (d *Dependencias) gravarElemento(w http.ResponseWriter, r *http.Request) {
	if _, ok := tiposTopologia[r.PathValue("tipo")]; !ok {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "tipo de elemento desconhecido")
		return
	}
	corpo, ok := lerCorpo(w, r)
	if !ok {
		return
	}
	d.comando("topologia.gravar_"+r.PathValue("tipo"), http.StatusCreated, func(http.ResponseWriter, *http.Request) (any, bool) {
		return map[string]any{"elemento": json.RawMessage(corpo), "versao_esperada": 0}, true
	})(w, r)
}

// atualizarElemento: PUT /api/topologia/{tipo}/{id}. O corpo traz o elemento com o campo "versao" que o Gestor viu.
// O id do corpo tem de ser o do caminho.
func (d *Dependencias) atualizarElemento(w http.ResponseWriter, r *http.Request) {
	tipoNome := r.PathValue("tipo")
	tipo, ok := tiposTopologia[tipoNome]
	if !ok {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "tipo de elemento desconhecido")
		return
	}
	corpo, ok := lerCorpo(w, r)
	if !ok {
		return
	}
	var campos map[string]json.RawMessage
	if err := json.Unmarshal(corpo, &campos); err != nil {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "o elemento tem de ser um objeto JSON")
		return
	}
	var versao int
	if err := json.Unmarshal(campos["versao"], &versao); err != nil || versao < 1 {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "o campo versao é obrigatório (a versão que viu)")
		return
	}
	var idCorpo string
	json.Unmarshal(campos[tipo.campoId], &idCorpo)
	if idCorpo != r.PathValue("id") {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "o identificador do corpo não é o do caminho")
		return
	}
	d.comando("topologia.gravar_"+tipoNome, http.StatusOK, func(http.ResponseWriter, *http.Request) (any, bool) {
		return map[string]any{"elemento": json.RawMessage(corpo), "versao_esperada": versao}, true
	})(w, r)
}

// removerElemento: DELETE /api/topologia/{tipo}/{id}?versao=N.
func (d *Dependencias) removerElemento(w http.ResponseWriter, r *http.Request) {
	tipo, ok := tiposTopologia[r.PathValue("tipo")]
	if !ok {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "tipo de elemento desconhecido")
		return
	}
	versao, err := strconv.Atoi(r.URL.Query().Get("versao"))
	if err != nil || versao < 1 {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "o parâmetro versao é obrigatório (inteiro ≥ 1)")
		return
	}
	d.comando("topologia.remover", http.StatusOK, func(http.ResponseWriter, *http.Request) (any, bool) {
		return map[string]any{"tipo": tipo.elemento, "id": r.PathValue("id"), "versao_esperada": versao}, true
	})(w, r)
}
