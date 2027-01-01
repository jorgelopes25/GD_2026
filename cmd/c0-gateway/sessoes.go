package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const (
	nomeCookie    = "tp_sessao"
	validadeCache = 10 * time.Second
)

var errSessaoInvalida = errors.New("sessão inexistente, terminada ou expirada")

// sessaoEmCache evita ir ao C9 em cada pedido. A expiração é sempre verificada com a hora local.
type sessaoEmCache struct {
	utilizador   string
	papel        string
	expiraEm     time.Time
	verificadaEm time.Time
}

// Sessoes cria, valida e termina sessões. No C9 só fica o SHA-256 do token.
type Sessoes struct {
	bd          AcessoDados
	rel         relogio.Relogio
	inatividade time.Duration

	mu    sync.Mutex
	cache map[string]sessaoEmCache
}

// NovasSessoes prepara a gestão de sessões. inatividade é SESSAO_INATIVIDADE (15 min por omissão).
func NovasSessoes(bd AcessoDados, rel relogio.Relogio, inatividade time.Duration) *Sessoes {
	return &Sessoes{bd: bd, rel: rel, inatividade: inatividade, cache: map[string]sessaoEmCache{}}
}

// hashToken é o SHA-256 do token em hexadecimal (64 caracteres, como a coluna leitura.sessao.token_hash).
func hashToken(token string) string {
	soma := sha256.Sum256([]byte(token))
	return hex.EncodeToString(soma[:])
}

func novoToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gerar token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Criar abre uma sessão e devolve o token em claro.
func (s *Sessoes) Criar(ctx context.Context, utilizador, papel string) (string, error) {
	token, err := novoToken()
	if err != nil {
		return "", err
	}
	h := hashToken(token)
	agora := s.rel.Agora()
	expira := agora.Add(s.inatividade)
	if err := s.bd.Executar(ctx, "leitura.criar_sessao", h, acessobd.CriarSessaoParams{
		TokenHash: h, Utilizador: utilizador, ExpiraEm: expira,
	}, nil); err != nil {
		return "", fmt.Errorf("criar sessão: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.esquecerExpiradas(agora)
	s.cache[h] = sessaoEmCache{utilizador: utilizador, papel: papel, expiraEm: expira, verificadaEm: agora}
	return token, nil
}

// Validar devolve o utilizador e o papel da sessão e renova a expiração (no C9, no máximo a cada 10 s).
func (s *Sessoes) Validar(ctx context.Context, token string) (string, string, error) {
	h := hashToken(token)
	agora := s.rel.Agora()

	s.mu.Lock()
	c, ok := s.cache[h]
	if ok && !agora.Before(c.expiraEm) {
		delete(s.cache, h)
		s.mu.Unlock()
		return "", "", errSessaoInvalida
	}
	s.mu.Unlock()
	if ok && agora.Sub(c.verificadaEm) < validadeCache {
		return c.utilizador, c.papel, nil
	}

	var sessao acessobd.Sessao
	err := s.bd.Executar(ctx, "leitura.tocar_sessao", h, acessobd.TocarSessaoParams{
		TokenHash: h, Agora: agora, NovaExpiracao: agora.Add(s.inatividade),
	}, &sessao)
	if errors.Is(err, acessobd.ErrNaoEncontrado) {
		s.esquecer(h)
		return "", "", errSessaoInvalida
	}
	if err != nil {
		return "", "", fmt.Errorf("renovar sessão: %w", err)
	}

	// O papel é relido para que uma mudança de papel ou desativação conte no máximo 10 s depois.
	var u acessobd.Utilizador
	err = s.bd.Executar(ctx, "leitura.obter_utilizador", sessao.Utilizador, acessobd.UtilizadorParams{Utilizador: sessao.Utilizador}, &u)
	if errors.Is(err, acessobd.ErrNaoEncontrado) || (err == nil && !u.Ativo) {
		s.esquecer(h)
		return "", "", errSessaoInvalida
	}
	if err != nil {
		return "", "", fmt.Errorf("obter utilizador da sessão: %w", err)
	}

	s.mu.Lock()
	s.cache[h] = sessaoEmCache{utilizador: u.Utilizador, papel: u.Papel, expiraEm: agora.Add(s.inatividade), verificadaEm: agora}
	s.mu.Unlock()
	return u.Utilizador, u.Papel, nil
}

// Terminar fecha a sessão no C9 e esquece-a. Terminar uma sessão que já não existe não é erro.
func (s *Sessoes) Terminar(ctx context.Context, token string) error {
	h := hashToken(token)
	s.esquecer(h)
	err := s.bd.Executar(ctx, "leitura.terminar_sessao", h, acessobd.TokenParams{TokenHash: h}, nil)
	if err != nil && !errors.Is(err, acessobd.ErrNaoEncontrado) {
		return fmt.Errorf("terminar sessão: %w", err)
	}
	return nil
}

func (s *Sessoes) esquecer(h string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, h)
}

// esquecerExpiradas limpa a cache de sessões abandonadas. Chamado com o mutex bloqueado.
func (s *Sessoes) esquecerExpiradas(agora time.Time) {
	for h, c := range s.cache {
		if !agora.Before(c.expiraEm) {
			delete(s.cache, h)
		}
	}
}
