package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// SessaoCacheada é uma sessão em cache local.
type SessaoCacheada struct {
	Utilizador  string
	Papel       string
	ExpiraEm    time.Time
	ArmazenaEm  time.Time
}

// GestorSessoes gerencia o cache de sessões e as operações em C9.
type GestorSessoes struct {
	comandos      Comandos
	cache         map[string]SessaoCacheada
	mu            sync.RWMutex
	cacheTempo    time.Duration
	inatividade   time.Duration
	relogio       relogio.Relogio
}

// NovoGestorSessoes cria um novo gerenciador de sessões.
func NovoGestorSessoes(comandos Comandos, relogio relogio.Relogio) *GestorSessoes {
	return &GestorSessoes{
		comandos:    comandos,
		cache:       make(map[string]SessaoCacheada),
		cacheTempo:  10 * time.Second,
		inatividade: 15 * time.Minute,
		relogio:     relogio,
	}
}

// CriarSessao cria uma nova sessão em C9 e armazena em cache.
func (gs *GestorSessoes) CriarSessao(ctx context.Context, tokenHash, utilizador, papel string, agora time.Time) error {
	expiracao := agora.Add(gs.inatividade)

	params := acessobd.CriarSessaoParams{
		TokenHash:  tokenHash,
		Utilizador: utilizador,
		ExpiraEm:   expiracao,
	}

	_, err := gs.comandos.Enviar(ctx, "leitura.criar_sessao", "", params)
	if err != nil {
		return fmt.Errorf("criar sessão: %w", err)
	}

	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.cache[tokenHash] = SessaoCacheada{
		Utilizador: utilizador,
		Papel:      papel,
		ExpiraEm:   expiracao,
		ArmazenaEm: agora,
	}

	return nil
}

// ObterSessao obtém uma sessão do cache ou de C9.
func (gs *GestorSessoes) ObterSessao(ctx context.Context, tokenHash string, agora time.Time) (string, string, error) {
	gs.mu.RLock()
	sessao, existe := gs.cache[tokenHash]
	gs.mu.RUnlock()

	if existe && agora.Sub(sessao.ArmazenaEm) < gs.cacheTempo && agora.Before(sessao.ExpiraEm) {
		return sessao.Utilizador, sessao.Papel, nil
	}

	params := acessobd.TokenParams{TokenHash: tokenHash}
	resp, err := gs.comandos.Enviar(ctx, "leitura.obter_sessao", "", params)
	if err != nil {
		return "", "", fmt.Errorf("obter sessão: %w", err)
	}

	var resultado map[string]any
	if err := json.Unmarshal(resp.Dados, &resultado); err != nil {
		return "", "", fmt.Errorf("desserializar resposta: %w", err)
	}

	utilizador, _ := resultado["utilizador"].(string)
	papel, _ := resultado["papel"].(string)
	expiraEmAny, _ := resultado["expira_em"]

	var expiraEm time.Time
	if str, ok := expiraEmAny.(string); ok {
		expiraEm, _ = time.Parse(time.RFC3339, str)
	}

	if agora.After(expiraEm) {
		return "", "", fmt.Errorf("sessão expirada")
	}

	gs.mu.Lock()
	defer gs.mu.Unlock()
	gs.cache[tokenHash] = SessaoCacheada{
		Utilizador: utilizador,
		Papel:      papel,
		ExpiraEm:   expiraEm,
		ArmazenaEm: agora,
	}

	return utilizador, papel, nil
}

// TocarSessao renova a data de expiração de uma sessão.
func (gs *GestorSessoes) TocarSessao(ctx context.Context, tokenHash string, agora time.Time) error {
	novaExpiracao := agora.Add(gs.inatividade)

	params := acessobd.TocarSessaoParams{
		TokenHash:     tokenHash,
		Agora:         agora,
		NovaExpiracao: novaExpiracao,
	}

	_, err := gs.comandos.Enviar(ctx, "leitura.tocar_sessao", "", params)
	if err != nil {
		return fmt.Errorf("tocar sessão: %w", err)
	}

	gs.mu.Lock()
	defer gs.mu.Unlock()
	if sessao, existe := gs.cache[tokenHash]; existe {
		sessao.ExpiraEm = novaExpiracao
		sessao.ArmazenaEm = agora
		gs.cache[tokenHash] = sessao
	}

	return nil
}

// TerminarSessao encerra uma sessão em C9 e remove do cache.
func (gs *GestorSessoes) TerminarSessao(ctx context.Context, tokenHash string) error {
	params := acessobd.TokenParams{TokenHash: tokenHash}
	_, err := gs.comandos.Enviar(ctx, "leitura.terminar_sessao", "", params)
	if err != nil {
		return fmt.Errorf("terminar sessão: %w", err)
	}

	gs.mu.Lock()
	defer gs.mu.Unlock()
	delete(gs.cache, tokenHash)

	return nil
}
