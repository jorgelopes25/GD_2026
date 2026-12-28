package main

import (
	"encoding/json"
	"net/http"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// corpoErro é o formato de todos os erros da API: {"erro": {"codigo": ..., "mensagem": ...}}.
type corpoErro struct {
	Erro detalheErro `json:"erro"`
}

type detalheErro struct {
	Codigo   string `json:"codigo"`
	Mensagem string `json:"mensagem"`
}

// Códigos próprios do C0 (não vêm dos serviços).
const (
	codigoTimeout               = "TIMEOUT"
	codigoNaoAutenticado        = "NAO_AUTENTICADO"
	codigoDemasiadasTentativas  = "DEMASIADAS_TENTATIVAS"
	codigoAutenticacaoDesligada = "AUTENTICACAO_DESLIGADA"
)

// escreverErro envia um erro no formato uniforme.
func escreverErro(w http.ResponseWriter, status int, codigo, mensagem string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(corpoErro{Erro: detalheErro{Codigo: codigo, Mensagem: mensagem}})
}

// escreverDados envia dados de sucesso (JSON). Sem dados, envia {}.
func escreverDados(w http.ResponseWriter, status int, dados json.RawMessage) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if len(dados) == 0 {
		dados = json.RawMessage(`{}`)
	}
	w.Write(dados)
}

// statusDoCodigo traduz o código de uma resposta do serviço no estado HTTP (tabela da T22).
func statusDoCodigo(c mensagens.CodigoResposta) int {
	switch c {
	case mensagens.CodigoInvalido:
		return http.StatusBadRequest
	case mensagens.CodigoProibido:
		return http.StatusForbidden
	case mensagens.CodigoNaoEncontrado:
		return http.StatusNotFound
	case mensagens.CodigoConflito, mensagens.CodigoDuplicado:
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}

// escreverErroDoServico envia uma resposta de falha de um serviço no formato de erro da API.
func escreverErroDoServico(w http.ResponseWriter, r mensagens.RespostaGestor) {
	mensagem := r.Erro
	if mensagem == "" {
		mensagem = string(r.Codigo)
	}
	escreverErro(w, statusDoCodigo(r.Codigo), string(r.Codigo), mensagem)
}
