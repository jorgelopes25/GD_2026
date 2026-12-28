package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// bdFalsa imita as operações leitura.* do C9, incluindo as regras de expiração de tocar_sessao.
type bdFalsa struct {
	mu           sync.Mutex
	utilizadores map[string]acessobd.Utilizador
	sessoes      map[string]acessobd.Sessao
	auditoria    []acessobd.RegistarAuditoriaParams
	concluidas   []acessobd.ConcluirAuditoriaParams
	chamadas     map[string]int
}

func novaBDFalsa() *bdFalsa {
	return &bdFalsa{utilizadores: map[string]acessobd.Utilizador{}, sessoes: map[string]acessobd.Sessao{}, chamadas: map[string]int{}}
}

func (b *bdFalsa) Executar(_ context.Context, operacao, chave string, params, resultado any) error {
	if chave == "" {
		return fmt.Errorf("%w: %s sem chave de ordenação", acessobd.ErrInvalido, operacao)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.chamadas[operacao]++
	bruto, _ := json.Marshal(params)
	switch operacao {
	case "leitura.contar_utilizadores":
		devolver(resultado, acessobd.ContagemResultado{N: int64(len(b.utilizadores))})
	case "leitura.criar_utilizador":
		var p acessobd.CriarUtilizadorParams
		json.Unmarshal(bruto, &p)
		b.utilizadores[p.Utilizador] = acessobd.Utilizador{Utilizador: p.Utilizador, HashPalavraPasse: p.Hash, Papel: p.Papel, Ativo: true}
	case "leitura.obter_utilizador":
		var p acessobd.UtilizadorParams
		json.Unmarshal(bruto, &p)
		u, ok := b.utilizadores[p.Utilizador]
		if !ok {
			return acessobd.ErrNaoEncontrado
		}
		devolver(resultado, u)
	case "leitura.criar_sessao":
		var p acessobd.CriarSessaoParams
		json.Unmarshal(bruto, &p)
		if len(p.TokenHash) != 64 {
			return acessobd.ErrInvalido
		}
		b.sessoes[p.TokenHash] = acessobd.Sessao{TokenHash: p.TokenHash, Utilizador: p.Utilizador, ExpiraEm: p.ExpiraEm}
	case "leitura.tocar_sessao":
		var p acessobd.TocarSessaoParams
		json.Unmarshal(bruto, &p)
		s, ok := b.sessoes[p.TokenHash]
		if !ok || s.Terminada || !s.ExpiraEm.After(p.Agora) {
			return acessobd.ErrNaoEncontrado
		}
		s.ExpiraEm = p.NovaExpiracao
		b.sessoes[p.TokenHash] = s
		devolver(resultado, s)
	case "leitura.terminar_sessao":
		var p acessobd.TokenParams
		json.Unmarshal(bruto, &p)
		s := b.sessoes[p.TokenHash]
		s.Terminada = true
		b.sessoes[p.TokenHash] = s
	case "leitura.registar_auditoria":
		var p acessobd.RegistarAuditoriaParams
		json.Unmarshal(bruto, &p)
		b.auditoria = append(b.auditoria, p)
	case "leitura.concluir_auditoria":
		var p acessobd.ConcluirAuditoriaParams
		json.Unmarshal(bruto, &p)
		b.concluidas = append(b.concluidas, p)
	}
	return nil
}

func (b *bdFalsa) contar(operacao string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.chamadas[operacao]
}

func devolver(destino, valor any) {
	if destino == nil {
		return
	}
	b, _ := json.Marshal(valor)
	json.Unmarshal(b, destino)
}

const palavraTeste = "Palavra-Secreta-123"

// ambiente é um C0 com autenticação ligada, BD falsa e relógio falso.
type ambiente struct {
	h    http.Handler
	bd   *bdFalsa
	rel  *relogio.Falso
	cmds *comandosFalsos
	log  *bytes.Buffer
}

func novoAmbiente(t *testing.T) *ambiente {
	t.Helper()
	bd := novaBDFalsa()
	for nome, papel := range map[string]string{"gestor": papelGestor, "consulta": papelConsulta} {
		hash, _ := bcrypt.GenerateFromPassword([]byte(palavraTeste), bcrypt.MinCost)
		bd.utilizadores[nome] = acessobd.Utilizador{Utilizador: nome, HashPalavraPasse: string(hash), Papel: papel, Ativo: true}
	}
	rel := relogio.NovoFalso(time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC))
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cmds := &comandosFalsos{resposta: gestor.Ok(map[string]any{"ok": true})}
	sessoes := NovasSessoes(bd, rel, 15*time.Minute)
	aut, err := NovoAutenticador(bd, sessoes, rel, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	d := &Dependencias{
		Comandos:  &comandosAuditados{proximo: cmds, bd: bd, rel: rel, log: log},
		Projecoes: projecoesVazias{}, Difusor: NovoDifusor(), Relogio: rel, Log: log,
		TimeoutComando: 2 * time.Second, Sessoes: sessoes, Autenticador: aut,
	}
	return &ambiente{h: novoRouter(d), bd: bd, rel: rel, cmds: cmds, log: &buf}
}

// pedido faz um pedido com cookie de sessão (se houver) e, se csrf, com X-Requested-With.
func (a *ambiente) pedido(metodo, caminho, corpo string, sessao *http.Cookie, csrf bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metodo, caminho, strings.NewReader(corpo))
	r.Header.Set("Content-Type", "application/json")
	if sessao != nil {
		r.AddCookie(sessao)
	}
	if csrf {
		r.Header.Set("X-Requested-With", "twinpark")
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

func (a *ambiente) entrar(utilizador, palavra string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"utilizador": utilizador, "palavra_passe": palavra})
	return a.pedido(http.MethodPost, "/api/sessao", string(b), nil, false)
}

// sessao entra e devolve o cookie, falhando o teste se o login não der 200.
func (a *ambiente) sessao(t *testing.T, utilizador string) *http.Cookie {
	t.Helper()
	w := a.entrar(utilizador, palavraTeste)
	if w.Code != http.StatusOK {
		t.Fatalf("login de %s = %d %s", utilizador, w.Code, w.Body.String())
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == nomeCookie {
			return c
		}
	}
	t.Fatal("login sem cookie de sessão")
	return nil
}

func TestAutenticacaoLoginCertoEErrado(t *testing.T) {
	a := novoAmbiente(t)
	w := a.entrar("gestor", palavraTeste)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"papel":"GESTOR"`) {
		t.Fatalf("login certo = %d %s", w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	if c.Name != nomeCookie || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || len(c.Value) < 40 {
		t.Errorf("cookie inesperado: %+v", c)
	}

	for _, caso := range []struct{ utilizador, palavra string }{{"gestor", "errada"}, {"fantasma", palavraTeste}} {
		w := a.entrar(caso.utilizador, caso.palavra)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "credenciais inválidas") {
			t.Errorf("login %s/%s = %d %s", caso.utilizador, caso.palavra, w.Code, w.Body.String())
		}
	}
}

func TestAutenticacaoSextaTentativaDa429(t *testing.T) {
	a := novoAmbiente(t)
	for i := 1; i <= 5; i++ {
		if w := a.entrar("gestor", "errada"); w.Code != http.StatusUnauthorized {
			t.Fatalf("tentativa %d = %d", i, w.Code)
		}
	}
	if w := a.entrar("gestor", palavraTeste); w.Code != http.StatusTooManyRequests {
		t.Fatalf("6.ª tentativa (mesmo certa) = %d; esperado 429", w.Code)
	}
	a.rel.Avancar(15 * time.Minute)
	if w := a.entrar("gestor", palavraTeste); w.Code != http.StatusOK {
		t.Fatalf("depois de 15 min = %d; esperado 200", w.Code)
	}
}

func TestAutenticacaoLimitePorIP(t *testing.T) {
	a := novoAmbiente(t)
	for i := 0; i < 5; i++ {
		a.entrar("fantasma"+string(rune('a'+i)), "errada")
	}
	if w := a.entrar("consulta", palavraTeste); w.Code != http.StatusTooManyRequests {
		t.Fatalf("6.ª tentativa do mesmo IP = %d; esperado 429", w.Code)
	}
}

func TestAutenticacaoSemCookieDa401(t *testing.T) {
	a := novoAmbiente(t)
	if w := a.pedido(http.MethodGet, "/api/estado", "", nil, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("sem cookie = %d", w.Code)
	}
	falso := &http.Cookie{Name: nomeCookie, Value: "inventado"}
	if w := a.pedido(http.MethodGet, "/api/estado", "", falso, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("cookie inventado = %d", w.Code)
	}
	if w := a.pedido(http.MethodPost, "/api/topologia/espaco", `{}`, nil, true); w.Code != http.StatusUnauthorized {
		t.Fatalf("escrita sem cookie = %d", w.Code)
	}
}

func TestAutenticacaoConsultaNaoEscreve(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "consulta")
	if w := a.pedido(http.MethodGet, "/api/estado", "", c, false); w.Code != http.StatusOK {
		t.Fatalf("CONSULTA a ler = %d", w.Code)
	}
	if w := a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01"}`, c, true); w.Code != http.StatusForbidden {
		t.Fatalf("CONSULTA a escrever = %d; esperado 403", w.Code)
	}
	if len(a.cmds.chamadas) != 0 {
		t.Fatal("o comando de CONSULTA não devia ter sido enviado")
	}
}

func TestAutenticacaoEscritaSemCabecalhoCSRF(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "gestor")
	if w := a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01"}`, c, false); w.Code != http.StatusForbidden {
		t.Fatalf("sem X-Requested-With = %d; esperado 403", w.Code)
	}
	w := a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01"}`, c, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("com X-Requested-With = %d %s", w.Code, w.Body.String())
	}
	if u := a.cmds.ultima(t).utilizador; u != "gestor" {
		t.Fatalf("o comando foi como %q; esperado gestor", u)
	}
}

func TestAutenticacaoEuETerminarSessao(t *testing.T) {
	a := novoAmbiente(t)
	c := a.sessao(t, "consulta")
	w := a.pedido(http.MethodGet, "/api/eu", "", c, false)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"utilizador":"consulta"`) || !strings.Contains(w.Body.String(), `"papel":"CONSULTA"`) {
		t.Fatalf("/api/eu = %d %s", w.Code, w.Body.String())
	}
	w = a.pedido(http.MethodDelete, "/api/sessao", "", c, true)
	if w.Code != http.StatusNoContent || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout = %d, cookies %v", w.Code, w.Result().Cookies())
	}
	if w := a.pedido(http.MethodGet, "/api/eu", "", c, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("depois do logout = %d; esperado 401", w.Code)
	}
}

func TestAutenticacaoCookieSecure(t *testing.T) {
	a := novoAmbiente(t)
	r := httptest.NewRequest(http.MethodPost, "http://twinpark.exemplo/api/sessao", strings.NewReader(`{"utilizador":"gestor","palavra_passe":"`+palavraTeste+`"}`))
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if !w.Result().Cookies()[0].Secure {
		t.Error("fora de localhost o cookie tem de levar Secure")
	}
	r = httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/sessao", strings.NewReader(`{"utilizador":"gestor","palavra_passe":"`+palavraTeste+`"}`))
	w = httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Result().Cookies()[0].Secure {
		t.Error("em localhost sem TLS o cookie não pode levar Secure (o browser não o enviaria)")
	}
}

func TestAutenticacaoPalavraPasseNuncaNosLogs(t *testing.T) {
	a := novoAmbiente(t)
	a.entrar("gestor", "Errada-Mas-Secreta-999")
	a.entrar("fantasma", palavraTeste)
	c := a.sessao(t, "gestor")
	a.pedido(http.MethodPost, "/api/topologia/espaco", `{"espaco_id":"CAIS01","palavra_passe":"`+palavraTeste+`"}`, c, true)
	if a.log.Len() == 0 {
		t.Fatal("nenhum log capturado")
	}
	for _, segredo := range []string{palavraTeste, "Errada-Mas-Secreta-999", c.Value} {
		if strings.Contains(a.log.String(), segredo) {
			t.Fatalf("o log contém um segredo (%q):\n%s", segredo, a.log.String())
		}
	}
}

func TestAutenticacaoUtilizadorInicial(t *testing.T) {
	bd := novaBDFalsa()
	ctx := context.Background()
	for _, palavra := range []string{"", "mudar-isto"} {
		if _, err := CriarUtilizadorInicial(ctx, bd, "gestor", palavra, bcrypt.MinCost); err == nil {
			t.Errorf("palavra-passe %q devia ser recusada", palavra)
		}
	}
	criado, err := CriarUtilizadorInicial(ctx, bd, "gestor", palavraTeste, bcrypt.MinCost)
	if err != nil || !criado {
		t.Fatalf("primeiro arranque: criado=%v erro=%v", criado, err)
	}
	u := bd.utilizadores["gestor"]
	if u.Papel != papelGestor || bcrypt.CompareHashAndPassword([]byte(u.HashPalavraPasse), []byte(palavraTeste)) != nil {
		t.Fatalf("utilizador criado mal: %+v", u)
	}
	if criado, _ := CriarUtilizadorInicial(ctx, bd, "outro", palavraTeste, bcrypt.MinCost); criado {
		t.Fatal("com utilizadores já existentes não devia criar outro")
	}
}
