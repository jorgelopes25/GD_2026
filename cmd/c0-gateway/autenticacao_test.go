package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// ComandosFalso é um mock do Comandos para testes.
type ComandosFalso struct {
	UtilizadorExiste bool
	SenhaCorreta     bool
	PaperUtilizador  string
}

func (cf *ComandosFalso) Enviar(ctx context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error) {
	resp := mensagens.RespostaGestor{}

	switch comando {
	case "leitura.contar_utilizadores":
		dados := map[string]any{"count": 0.0}
		if cf.UtilizadorExiste {
			dados = map[string]any{"count": 1.0}
		}
		b, _ := json.Marshal(dados)
		resp.Dados = b
	case "leitura.obter_utilizador":
		if cf.UtilizadorExiste {
			dados := map[string]any{
				"utilizador": "gestor",
				"papel":      cf.PaperUtilizador,
			}
			b, _ := json.Marshal(dados)
			resp.Dados = b
		}
	}

	return resp, nil
}

func TestVerificarSenha(t *testing.T) {
	senha := "senha123"
	hash, _ := bcrypt.GenerateFromPassword([]byte(senha), bcrypt.DefaultCost)
	
	if !VerificarSenha(senha, string(hash)) {
		t.Error("VerificarSenha: esperado verdadeiro para senha correta")
	}
	
	if VerificarSenha("wrongpassword", string(hash)) {
		t.Error("VerificarSenha: esperado falso para senha incorreta")
	}
}

func TestGerarToken(t *testing.T) {
	token1, err := GerarToken()
	if err != nil {
		t.Fatalf("GerarToken: %v", err)
	}
	
	token2, err := GerarToken()
	if err != nil {
		t.Fatalf("GerarToken: %v", err)
	}
	
	if token1 == token2 {
		t.Error("GerarToken: tokens gerados não deveriam ser iguais")
	}
	
	if len(token1) == 0 {
		t.Error("GerarToken: token vazio")
	}
}

func TestHashToken(t *testing.T) {
	token := "token123"
	hash1 := HashToken(token)
	hash2 := HashToken(token)
	
	if hash1 != hash2 {
		t.Error("HashToken: hashes do mesmo token deveriam ser iguais")
	}
	
	token2 := "token456"
	hash3 := HashToken(token2)
	
	if hash1 == hash3 {
		t.Error("HashToken: hashes de tokens diferentes não deveriam ser iguais")
	}
}

func TestVerificarTentativas(t *testing.T) {
	log := slog.Default()
	ga := NovoGestorAutenticacao(&ComandosFalso{}, log)
	
	agora := time.Unix(1000, 0)
	chave := "utilizador:ip"
	
	for i := 0; i < 5; i++ {
		if err := ga.VerificarTentativas(context.Background(), chave, agora); err != nil {
			t.Fatalf("VerificarTentativas: esperado sucesso na tentativa %d", i+1)
		}
		ga.RegistarTentativaFalhada(chave, agora)
	}
	
	if err := ga.VerificarTentativas(context.Background(), chave, agora); err == nil {
		t.Error("VerificarTentativas: esperado erro na 6ª tentativa")
	}
}

func TestLimparTentativas(t *testing.T) {
	log := slog.Default()
	ga := NovoGestorAutenticacao(&ComandosFalso{}, log)
	
	agora := time.Unix(1000, 0)
	chave := "utilizador:ip"
	
	for i := 0; i < 5; i++ {
		ga.RegistarTentativaFalhada(chave, agora)
	}
	
	ga.LimparTentativas(chave)
	
	if err := ga.VerificarTentativas(context.Background(), chave, agora); err != nil {
		t.Error("VerificarTentativas: esperado sucesso após limpar tentativas")
	}
}

func TestGestorSessoes(t *testing.T) {
	comandos := &ComandosFalso{UtilizadorExiste: true, PaperUtilizador: "GESTOR"}
	rel := relogio.NovoFalso(time.Unix(1000, 0))
	gs := NovoGestorSessoes(comandos, rel)
	
	ctx := context.Background()
	tokenHash := "token_hash_123"
	utilizador := "gestor"
	papel := "GESTOR"
	agora := rel.Agora()
	
	err := gs.CriarSessao(ctx, tokenHash, utilizador, papel, agora)
	if err != nil {
		t.Fatalf("CriarSessao: %v", err)
	}
	
	u, p, err := gs.ObterSessao(ctx, tokenHash, agora)
	if err != nil || u != utilizador || p != papel {
		t.Errorf("ObterSessao: esperado (%s, %s), obtive (%s, %s), erro: %v", utilizador, papel, u, p, err)
	}
	
	rel.Avancar(5 * time.Minute)
	agora = rel.Agora()
	
	err = gs.TocarSessao(ctx, tokenHash, agora)
	if err != nil {
		t.Fatalf("TocarSessao: %v", err)
	}
	
	rel.Avancar(16 * time.Minute)
	agora = rel.Agora()
	
	_, _, err = gs.ObterSessao(ctx, tokenHash, agora)
	if err == nil {
		t.Error("ObterSessao: esperado erro para sessão expirada")
	}
	
	tokenHash2 := "token_hash_456"
	gs.CriarSessao(ctx, tokenHash2, "gestor2", "GESTOR", agora)
	
	err = gs.TerminarSessao(ctx, tokenHash2)
	if err != nil {
		t.Fatalf("TerminarSessao: %v", err)
	}
}
