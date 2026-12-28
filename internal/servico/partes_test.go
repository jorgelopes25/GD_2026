package servico

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCorrerPartesUmaFalhaTerminaTodas(t *testing.T) {
	outraParou := make(chan struct{})
	err := CorrerPartes(context.Background(), map[string]func(context.Context) error{
		"falha": func(context.Context) error { return errors.New("rebentou") },
		"outra": func(ctx context.Context) error { <-ctx.Done(); close(outraParou); return ctx.Err() },
	})
	if err == nil || !strings.Contains(err.Error(), "falha") || !strings.Contains(err.Error(), "rebentou") {
		t.Fatalf("erro: %v", err)
	}
	select {
	case <-outraParou:
	default:
		t.Fatal("a outra parte não foi parada")
	}
}

func TestCorrerPartesFimDoContextoNaoEErro(t *testing.T) {
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	err := CorrerPartes(ctx, map[string]func(context.Context) error{
		"a": func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
		"b": func(ctx context.Context) error { <-ctx.Done(); return nil },
	})
	if err != nil {
		t.Fatalf("erro: %v", err)
	}
}

func TestCorrerPartesParteQueTerminaCedoEErro(t *testing.T) {
	err := CorrerPartes(context.Background(), map[string]func(context.Context) error{
		"cedo":  func(context.Context) error { return nil },
		"outra": func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	})
	if err == nil || !strings.Contains(err.Error(), "cedo") {
		t.Fatalf("erro: %v", err)
	}
}
