package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// SessoesMiddleware é o middleware que valida a sessão antes de executar o handler.
type SessoesMiddleware struct {
	gs  *GestorSessoes
	deps *Dependencias
}

// NovoSessoesMiddleware cria um novo middleware de sessões.
func NovoSessoesMiddleware(gs *GestorSessoes, deps *Dependencias) *SessoesMiddleware {
	return &SessoesMiddleware{gs: gs, deps: deps}
}

// Proteger protege uma rota exigindo autenticação e renovando a sessão.
func (sm *SessoesMiddleware) Proteger(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := ExtraireToken(r)
		if token == "" {
			escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, MensagemCredenciaisInvalidas)
			return
		}

		tokenHash := HashToken(token)
		agora := sm.deps.Relogio.Agora()

		utilizador, papel, err := sm.gs.ObterSessao(r.Context(), tokenHash, agora)
		if err != nil {
			escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, MensagemCredenciaisInvalidas)
			return
		}

		if err := sm.gs.TocarSessao(r.Context(), tokenHash, agora); err != nil {
			sm.deps.Log.Error("renovar sessão", "erro", err)
		}

		ctx := context.WithValue(r.Context(), chaveUtilizador{}, utilizador)
		ctx = context.WithValue(ctx, chavePapel{}, papel)
		h(w, r.WithContext(ctx))
	}
}

// ProtegerEscrita protege uma rota de escrita exigindo papel GESTOR e CSRF.
func (sm *SessoesMiddleware) ProtegerEscrita(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Requested-With") != "twinpark" {
			escreverErro(w, http.StatusForbidden, codigoProibido, "proteção CSRF: cabeçalho X-Requested-With ausente")
			return
		}

		sm.Proteger(func(w http.ResponseWriter, r *http.Request) {
			papel, ok := r.Context().Value(chavePapel{}).(string)
			if !ok || papel != "GESTOR" {
				escreverErro(w, http.StatusForbidden, codigoProibido, "papel insuficiente")
				return
			}
			h(w, r)
		})(w, r)
	}
}

// chavePapel guarda no contexto do pedido o papel do utilizador.
type chavePapel struct{}

// papelDe obtém o papel do utilizador do contexto.
func papelDe(r *http.Request) string {
	if p, ok := r.Context().Value(chavePapel{}).(string); ok {
		return p
	}
	return ""
}

// rotaSessao configura as rotas de autenticação.
func (d *Dependencias) rotaSessao(sm *SessoesMiddleware, mux *http.ServeMux) {
	mux.HandleFunc("POST /api/sessao", d.login)
	mux.HandleFunc("DELETE /api/sessao", sm.Proteger(d.logout))
	mux.HandleFunc("GET /api/eu", sm.Proteger(d.obterEu))
}

// login trata POST /api/sessao.
func (d *Dependencias) login(w http.ResponseWriter, r *http.Request) {
	var corpo CorpoLogin
	if err := json.NewDecoder(r.Body).Decode(&corpo); err != nil {
		escreverErro(w, http.StatusBadRequest, codigoInvalido, "corpo JSON inválido")
		return
	}

	chaveIP := extrairIP(r) + ":" + corpo.Utilizador
	agora := d.Relogio.Agora()

	ga := NovoGestorAutenticacao(d.Comandos, d.Log)
	if err := ga.VerificarTentativas(r.Context(), chaveIP, agora); err != nil {
		escreverErro(w, http.StatusTooManyRequests, codigoMuitoRapido, "demasiadas tentativas falhas")
		return
	}

	utilizador, papel, err := ga.ObterUtilizador(r.Context(), corpo.Utilizador)
	if err != nil {
		ga.RegistarTentativaFalhada(chaveIP, agora)
		escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, MensagemCredenciaisInvalidas)
		return
	}

	if !VerificarSenha(corpo.PalavraChave, "") {
		ga.RegistarTentativaFalhada(chaveIP, agora)
		escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, MensagemCredenciaisInvalidas)
		return
	}

	token, err := GerarToken()
	if err != nil {
		escreverErro(w, http.StatusInternalServerError, codigoErroInterno, "não conseguiu gerar token")
		return
	}

	tokenHash := HashToken(token)
	gs := NovoGestorSessoes(d.Comandos, d.Relogio)
	if err := gs.CriarSessao(r.Context(), tokenHash, utilizador, papel, agora); err != nil {
		d.Log.Error("criar sessão", "erro", err)
		escreverErro(w, http.StatusInternalServerError, codigoErroInterno, "não conseguiu criar sessão")
		return
	}

	ga.LimparTentativas(chaveIP)

	w.Header().Set("Set-Cookie", CookieSeguro(token, agora.Add(15*60), false, true).String())

	escreverDados(w, http.StatusOK, RespostaLogin{
		Utilizador: utilizador,
		Papel:      papel,
	})
}

// logout trata DELETE /api/sessao.
func (d *Dependencias) logout(w http.ResponseWriter, r *http.Request) {
	token := ExtraireToken(r)
	if token == "" {
		escreverErro(w, http.StatusBadRequest, codigoInvalido, "sem sessão ativa")
		return
	}

	tokenHash := HashToken(token)
	gs := NovoGestorSessoes(d.Comandos, d.Relogio)
	if err := gs.TerminarSessao(r.Context(), tokenHash); err != nil {
		d.Log.Error("terminar sessão", "erro", err)
	}

	w.Header().Set("Set-Cookie", CookieSeguro("", d.Relogio.Agora(), false, true).String())
	w.WriteHeader(http.StatusNoContent)
}

// obterEu trata GET /api/eu.
func (d *Dependencias) obterEu(w http.ResponseWriter, r *http.Request) {
	utilizador := utilizadorDe(r)
	papel := papelDe(r)

	escreverDados(w, http.StatusOK, map[string]any{
		"utilizador": utilizador,
		"papel":      papel,
	})
}

// extrairIP extrai o IP do cliente do pedido.
func extrairIP(r *http.Request) string {
	ip := r.Header.Get("X-Forwarded-For")
	if ip != "" {
		ip = strings.Split(ip, ",")[0]
		return strings.TrimSpace(ip)
	}

	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip == "" {
		ip = r.RemoteAddr
	}
	return ip
}

// Códigos de erro
const (
	codigoNaoAutenticado = "NAO_AUTENTICADO"
	codigoProibido       = "PROIBIDO"
	codigoInvalido       = "INVALIDO"
	codigoMuitoRapido    = "MUITO_RAPIDO"
	codigoErroInterno    = "ERRO_INTERNO"
	codigoSemAutenticacao = "SEM_AUTENTICACAO"
)
