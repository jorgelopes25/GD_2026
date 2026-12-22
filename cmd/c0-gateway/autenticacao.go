package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/grupo4/pentagono-twinpark/internal/config"
)

// GestorAutenticacao gerencia login e controle de tentativas.
type GestorAutenticacao struct {
	comandos            Comandos
	log                 *slog.Logger
	tentativasLimite    int
	janelaTentativas    time.Duration
	tentativas          map[string][]time.Time
	hashPadraoSenha     string
}

// NovoGestorAutenticacao cria um novo gerenciador de autenticação.
func NovoGestorAutenticacao(comandos Comandos, log *slog.Logger) *GestorAutenticacao {
	hashPadrao, _ := bcrypt.GenerateFromPassword([]byte("invalido"), bcrypt.DefaultCost)
	return &GestorAutenticacao{
		comandos:            comandos,
		log:                 log,
		tentativasLimite:    5,
		janelaTentativas:    15 * time.Minute,
		tentativas:          make(map[string][]time.Time),
		hashPadraoSenha:     string(hashPadrao),
	}
}

// CorpoLogin é o corpo do pedido POST /api/sessao.
type CorpoLogin struct {
	Utilizador    string `json:"utilizador"`
	PalavraChave  string `json:"palavra_passe"`
}

// RespostaLogin é a resposta do login bem-sucedido.
type RespostaLogin struct {
	Utilizador string `json:"utilizador"`
	Papel      string `json:"papel"`
}

// VerificarTentativas verifica se o utilizador ou IP excedeu o limite de tentativas.
func (ga *GestorAutenticacao) VerificarTentativas(ctx context.Context, chave string, agora time.Time) error {
	tentativas := ga.tentativas[chave]
	var recentes []time.Time

	for _, t := range tentativas {
		if agora.Sub(t) < ga.janelaTentativas {
			recentes = append(recentes, t)
		}
	}

	ga.tentativas[chave] = recentes

	if len(recentes) >= ga.tentativasLimite {
		return fmt.Errorf("muitas tentativas")
	}
	return nil
}

// RegistarTentativaFalhada registra uma tentativa falhada.
func (ga *GestorAutenticacao) RegistarTentativaFalhada(chave string, agora time.Time) {
	ga.tentativas[chave] = append(ga.tentativas[chave], agora)
}

// LimparTentativas limpa as tentativas falhadas para um utilizador (após sucesso).
func (ga *GestorAutenticacao) LimparTentativas(chave string) {
	delete(ga.tentativas, chave)
}

// VerificarSenha compara a senha fornecida com o hash armazenado.
func VerificarSenha(senhaFornecida, hashArmazenado string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hashArmazenado), []byte(senhaFornecida)) == nil
}

// GerarToken gera um token aleatório de 32 bytes em base64url.
func GerarToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("gerar token aleatório: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashToken calcula o SHA-256 do token.
func HashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return base64.StdEncoding.EncodeToString(h[:])
}

// CriarUtilizadorPadrao cria o utilizador GESTOR se não houver nenhum.
func CriarUtilizadorPadrao(ctx context.Context, comandos Comandos, log *slog.Logger) error {
	utilizador := config.Texto("GESTOR_UTILIZADOR", "gestor")
	palavra := config.Texto("GESTOR_PALAVRA_PASSE", "")

	if palavra == "" || palavra == "mudar-isto" {
		log.Error("palavra-passe do gestor vazia ou padrão", "GESTOR_PALAVRA_PASSE", palavra)
		return fmt.Errorf("GESTOR_PALAVRA_PASSE inválida: recusando arrancar")
	}

	resp, err := comandos.Enviar(ctx, "leitura.contar_utilizadores", "", map[string]any{})
	if err != nil {
		return fmt.Errorf("contar utilizadores: %w", err)
	}

	var resultado map[string]any
	if err := json.Unmarshal(resp.Dados, &resultado); err != nil {
		return fmt.Errorf("desserializar resposta: %w", err)
	}

	count, ok := resultado["count"].(float64)
	if !ok || count > 0 {
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(palavra), 12)
	if err != nil {
		return fmt.Errorf("gerar bcrypt: %w", err)
	}

	params := map[string]any{
		"utilizador": utilizador,
		"senha_hash": string(hash),
		"papel":      "GESTOR",
	}

	_, err = comandos.Enviar(ctx, "leitura.criar_utilizador", "", params)
	if err != nil {
		return fmt.Errorf("criar utilizador: %w", err)
	}

	log.Info("utilizador gestor criado", "utilizador", utilizador)
	return nil
}

// ObterUtilizador obtém as informações do utilizador (nome e papel).
// Retorna (utilizador, papel, erro).
func (ga *GestorAutenticacao) ObterUtilizador(ctx context.Context, utilizador string) (string, string, error) {
	resp, err := ga.comandos.Enviar(ctx, "leitura.obter_utilizador", "", map[string]any{"utilizador": utilizador})
	if err != nil {
		return "", "", fmt.Errorf("obter utilizador: %w", err)
	}

	var resultado map[string]any
	if err := json.Unmarshal(resp.Dados, &resultado); err != nil {
		return "", "", fmt.Errorf("desserializar resposta: %w", err)
	}

	papel, _ := resultado["papel"].(string)
	return utilizador, papel, nil
}

// CookieSeguro cria um cookie de sessão com os atributos corretos.
func CookieSeguro(token string, expiracao time.Time, tlsAtivo bool, ehLocalhost bool) *http.Cookie {
	secure := tlsAtivo && !ehLocalhost
	return &http.Cookie{
		Name:     "tp_sessao",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   secure,
		Expires:  expiracao,
	}
}

// ExtraireToken extrai o token do cookie da requisição.
func ExtraireToken(r *http.Request) string {
	cookie, err := r.Cookie("tp_sessao")
	if err != nil {
		return ""
	}
	return cookie.Value
}

// MensagemCredenciaisInvalidas é a mensagem de erro genérica para evitar ataques.
const MensagemCredenciaisInvalidas = "credenciais inválidas"
