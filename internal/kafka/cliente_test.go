package kafka

import (
	"strings"
	"testing"
	"time"
)

func TestProximoAtrasoDobraAteOMaximo(t *testing.T) {
	atraso := atrasoInicial
	esperados := []time.Duration{200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond,
		1600 * time.Millisecond, 3200 * time.Millisecond, 6400 * time.Millisecond, atrasoMaximo, atrasoMaximo}
	for i, esperado := range esperados {
		atraso = proximoAtraso(atraso)
		if atraso != esperado {
			t.Fatalf("passo %d: atraso = %v, esperado %v", i, atraso, esperado)
		}
	}
}

func TestCredenciais(t *testing.T) {
	casos := []struct {
		nome          string
		cfg           Config
		env           map[string]string
		utilizador    string
		senha         string
		esperaErroCom string
	}{
		{nome: "sem nada: ligação sem autenticação", cfg: Config{Origem: "c1-aquisicao"}},
		{nome: "KAFKA_UTILIZADOR e KAFKA_SENHA (Compose)", cfg: Config{Origem: "c1-aquisicao"},
			env:        map[string]string{"KAFKA_UTILIZADOR": "c1-aquisicao", "KAFKA_SENHA": "s1"},
			utilizador: "c1-aquisicao", senha: "s1"},
		{nome: "KAFKA_UTILIZADOR com a palavra-passe do .env", cfg: Config{Origem: "c1-aquisicao"},
			env:        map[string]string{"KAFKA_UTILIZADOR": "admin", "KAFKA_SENHA_ADMIN": "sa", "KAFKA_SENHA_C1_AQUISICAO": "s1"},
			utilizador: "admin", senha: "sa"},
		{nome: "go run: a origem é o utilizador", cfg: Config{Origem: "c1-aquisicao"},
			env:        map[string]string{"KAFKA_SENHA_C1_AQUISICAO": "s1", "KAFKA_SENHA_ADMIN": "sa"},
			utilizador: "c1-aquisicao", senha: "s1"},
		{nome: "a Config ganha ao ambiente", cfg: Config{Origem: "medir-c9", Utilizador: UtilizadorAdmin},
			env:        map[string]string{"KAFKA_UTILIZADOR": "c1-aquisicao", "KAFKA_SENHA": "s1", "KAFKA_SENHA_ADMIN": "sa"},
			utilizador: "admin", senha: "sa"},
		{nome: "utilizador sem palavra-passe", cfg: Config{Origem: "medir-c9", Utilizador: UtilizadorAdmin},
			esperaErroCom: "KAFKA_SENHA_ADMIN"},
		{nome: "uma origem sem utilizador não passa a admin", cfg: Config{Origem: "outro"},
			env: map[string]string{"KAFKA_SENHA_ADMIN": "sa"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			for _, v := range []string{"KAFKA_UTILIZADOR", "KAFKA_SENHA", "KAFKA_SENHA_ADMIN", "KAFKA_SENHA_C1_AQUISICAO"} {
				t.Setenv(v, c.env[v])
			}
			u, s, err := c.cfg.credenciais()
			if c.esperaErroCom != "" {
				if err == nil || !strings.Contains(err.Error(), c.esperaErroCom) {
					t.Fatalf("erro = %v, esperado um que diga %s", err, c.esperaErroCom)
				}
				return
			}
			if err != nil || u != c.utilizador || s != c.senha {
				t.Fatalf("credenciais() = %q, %q, %v; esperado %q, %q", u, s, err, c.utilizador, c.senha)
			}
		})
	}
}
