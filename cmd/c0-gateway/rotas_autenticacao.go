package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// chavePapel guarda no contexto do pedido o papel de quem o fez.
type chavePapel struct{}

func papelDe(r *http.Request) string {
	if p, ok := r.Context().Value(chavePapel{}).(string); ok {
		return p
	}
	return ""
}

func comUtilizador(r *http.Request, utilizador, papel string) *http.Request {
	ctx := context.WithValue(r.Context(), chaveUtilizador{}, utilizador)
	return r.WithContext(context.WithValue(ctx, chavePapel{}, papel))
}

func escrita(metodo string) bool {
	return metodo != http.MethodGet && metodo != http.MethodHead
}

// exigirSessao aceita qualquer papel. Sem autenticação (SEM_AUTENTICACAO=1), entra como GESTOR de desenvolvimento.
func (d *Dependencias) exigirSessao(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Sessoes == nil {
			h(w, comUtilizador(r, utilizadorDoDesenvolvimento, papelGestor))
			return
		}
		c, err := r.Cookie(nomeCookie)
		if err != nil || c.Value == "" {
			escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, "sessão inexistente ou expirada")
			return
		}
		utilizador, papel, err := d.Sessoes.Validar(r.Context(), c.Value)
		if errors.Is(err, errSessaoInvalida) {
			escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, "sessão inexistente ou expirada")
			return
		}
		if err != nil {
			d.Log.Error("validar sessão", "erro", err)
			escreverErro(w, http.StatusServiceUnavailable, string(mensagens.CodigoErroInterno), "não foi possível validar a sessão")
			return
		}
		h(w, comUtilizador(r, utilizador, papel))
	}
}

// exigirCSRF obriga as escritas a trazer X-Requested-With: twinpark (um formulário de outro site não o consegue pôr).
func (d *Dependencias) exigirCSRF(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.Sessoes != nil && escrita(r.Method) && r.Header.Get("X-Requested-With") != "twinpark" {
			escreverErro(w, http.StatusForbidden, string(mensagens.CodigoProibido), "falta o cabeçalho X-Requested-With: twinpark")
			return
		}
		h(w, r)
	}
}

// exigir protege uma rota da API: sessão válida e, nas escritas, proteção CSRF e papel GESTOR.
func (d *Dependencias) exigir(h http.HandlerFunc) http.HandlerFunc {
	return d.exigirSessao(d.exigirCSRF(func(w http.ResponseWriter, r *http.Request) {
		if escrita(r.Method) && papelDe(r) != papelGestor {
			escreverErro(w, http.StatusForbidden, string(mensagens.CodigoProibido), "só o papel GESTOR pode fazer alterações")
			return
		}
		h(w, r)
	}))
}

// entrar trata POST /api/sessao.
func (d *Dependencias) entrar(w http.ResponseWriter, r *http.Request) {
	if d.Autenticador == nil {
		escreverErro(w, http.StatusServiceUnavailable, codigoAutenticacaoDesligada, "autenticação desligada (SEM_AUTENTICACAO=1)")
		return
	}
	b, ok := lerCorpo(w, r)
	if !ok {
		return
	}
	var corpo struct {
		Utilizador   string `json:"utilizador"`
		PalavraPasse string `json:"palavra_passe"`
	}
	if err := json.Unmarshal(b, &corpo); err != nil || corpo.Utilizador == "" || corpo.PalavraPasse == "" {
		escreverErro(w, http.StatusBadRequest, string(mensagens.CodigoInvalido), "utilizador e palavra_passe são obrigatórios")
		return
	}

	token, u, err := d.Autenticador.Entrar(r.Context(), corpo.Utilizador, corpo.PalavraPasse, ipDe(r))
	switch {
	case errors.Is(err, errDemasiadasTentativas):
		escreverErro(w, http.StatusTooManyRequests, codigoDemasiadasTentativas, "demasiadas tentativas falhadas; tenta daqui a 15 minutos")
		return
	case errors.Is(err, errCredenciais):
		d.Log.Info("login recusado", "utilizador", corpo.Utilizador, "ip", ipDe(r))
		escreverErro(w, http.StatusUnauthorized, codigoNaoAutenticado, "credenciais inválidas")
		return
	case err != nil:
		d.Log.Error("login falhou", "utilizador", corpo.Utilizador, "erro", err)
		escreverErro(w, http.StatusServiceUnavailable, string(mensagens.CodigoErroInterno), "não foi possível iniciar a sessão")
		return
	}

	d.Log.Info("sessão iniciada", "utilizador", u.Utilizador, "papel", u.Papel)
	http.SetCookie(w, &http.Cookie{
		Name: nomeCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: d.TLS || !pedidoLocal(r),
	})
	escreverUtilizador(w, u.Utilizador, u.Papel)
}

// sair trata DELETE /api/sessao.
func (d *Dependencias) sair(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(nomeCookie); err == nil && d.Sessoes != nil {
		if err := d.Sessoes.Terminar(r.Context(), c.Value); err != nil {
			d.Log.Error("terminar sessão", "utilizador", utilizadorDe(r), "erro", err)
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: nomeCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: d.TLS || !pedidoLocal(r),
	})
	w.WriteHeader(http.StatusNoContent)
}

// eu trata GET /api/eu.
func (d *Dependencias) eu(w http.ResponseWriter, r *http.Request) {
	escreverUtilizador(w, utilizadorDe(r), papelDe(r))
}

func escreverUtilizador(w http.ResponseWriter, utilizador, papel string) {
	b, _ := json.Marshal(map[string]string{"utilizador": utilizador, "papel": papel})
	escreverDados(w, http.StatusOK, b)
}

// ipDe usa só o endereço da ligação: X-Forwarded-For pode ser forjado e não há proxy à frente do C0.
func ipDe(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// pedidoLocal diz se o pedido foi feito para localhost (desenvolvimento sem TLS).
func pedidoLocal(r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
