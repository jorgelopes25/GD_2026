package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// AcessoDados é o que o C0 precisa do C9. O acessobd.Cliente cumpre-o; os testes usam um falso.
type AcessoDados interface {
	Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
}

const (
	papelGestor   = "GESTOR"
	papelConsulta = "CONSULTA"
	custoBcrypt   = 12
	maxFalhas     = 5
	janelaFalhas  = 15 * time.Minute
)

var (
	errCredenciais          = errors.New("credenciais inválidas")
	errDemasiadasTentativas = errors.New("demasiadas tentativas falhadas")
)

// CriarUtilizadorInicial cria o primeiro GESTOR quando a tabela de utilizadores está vazia.
// Recusa uma palavra-passe vazia ou a do .env.example, mesmo que já existam utilizadores.
func CriarUtilizadorInicial(ctx context.Context, bd AcessoDados, utilizador, palavraPasse string, custo int) (bool, error) {
	if palavraPasse == "" || palavraPasse == "mudar-isto" {
		return false, errors.New("GESTOR_PALAVRA_PASSE vazia ou igual a 'mudar-isto': define uma palavra-passe no .env antes de arrancar o C0")
	}
	if utilizador == "" {
		return false, errors.New("GESTOR_UTILIZADOR vazio")
	}
	var contagem acessobd.ContagemResultado
	if err := bd.Executar(ctx, "leitura.contar_utilizadores", "utilizadores", struct{}{}, &contagem); err != nil {
		return false, fmt.Errorf("contar utilizadores: %w", err)
	}
	if contagem.N > 0 {
		return false, nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(palavraPasse), custo)
	if err != nil {
		return false, fmt.Errorf("calcular hash da palavra-passe: %w", err)
	}
	if err := bd.Executar(ctx, "leitura.criar_utilizador", utilizador, acessobd.CriarUtilizadorParams{
		Utilizador: utilizador, Hash: string(hash), Papel: papelGestor,
	}, nil); err != nil {
		return false, fmt.Errorf("criar utilizador %s: %w", utilizador, err)
	}
	return true, nil
}

// Autenticador valida credenciais e abre sessões, com limite de tentativas falhadas.
type Autenticador struct {
	bd      AcessoDados
	sessoes *Sessoes
	rel     relogio.Relogio
	limite  *limitador
	// hashFalso é comparado quando o utilizador não existe, para que a resposta demore o mesmo.
	hashFalso []byte
}

// NovoAutenticador prepara o autenticador. custo é o custo do bcrypt (12 em produção).
func NovoAutenticador(bd AcessoDados, sessoes *Sessoes, rel relogio.Relogio, custo int) (*Autenticador, error) {
	hashFalso, err := bcrypt.GenerateFromPassword([]byte("utilizador-inexistente"), custo)
	if err != nil {
		return nil, fmt.Errorf("calcular hash fixo: %w", err)
	}
	return &Autenticador{
		bd: bd, sessoes: sessoes, rel: rel, hashFalso: hashFalso,
		limite: &limitador{falhas: map[string][]time.Time{}, max: maxFalhas, janela: janelaFalhas},
	}, nil
}

// Entrar valida as credenciais e cria uma sessão. Devolve o token em claro, que só vai para o cookie.
func (a *Autenticador) Entrar(ctx context.Context, utilizador, palavraPasse, ip string) (string, acessobd.Utilizador, error) {
	agora := a.rel.Agora()
	chaveUtilizador, chaveIP := "u:"+utilizador, "ip:"+ip
	if a.limite.bloqueado(chaveUtilizador, agora) || a.limite.bloqueado(chaveIP, agora) {
		return "", acessobd.Utilizador{}, errDemasiadasTentativas
	}

	var u acessobd.Utilizador
	err := a.bd.Executar(ctx, "leitura.obter_utilizador", utilizador, acessobd.UtilizadorParams{Utilizador: utilizador}, &u)
	switch {
	case errors.Is(err, acessobd.ErrNaoEncontrado):
		bcrypt.CompareHashAndPassword(a.hashFalso, []byte(palavraPasse))
		a.falhou(chaveUtilizador, chaveIP, agora)
		return "", acessobd.Utilizador{}, errCredenciais
	case err != nil:
		return "", acessobd.Utilizador{}, fmt.Errorf("obter utilizador: %w", err)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.HashPalavraPasse), []byte(palavraPasse)) != nil || !u.Ativo {
		a.falhou(chaveUtilizador, chaveIP, agora)
		return "", acessobd.Utilizador{}, errCredenciais
	}

	a.limite.limpar(chaveUtilizador)
	token, err := a.sessoes.Criar(ctx, u.Utilizador, u.Papel)
	if err != nil {
		return "", acessobd.Utilizador{}, err
	}
	return token, u, nil
}

func (a *Autenticador) falhou(chaveUtilizador, chaveIP string, agora time.Time) {
	a.limite.falhou(chaveUtilizador, agora)
	a.limite.falhou(chaveIP, agora)
}

// limitador conta falhas por chave numa janela deslizante.
type limitador struct {
	mu     sync.Mutex
	falhas map[string][]time.Time
	max    int
	janela time.Duration
}

func (l *limitador) bloqueado(chave string, agora time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recentes(chave, agora)) >= l.max
}

func (l *limitador) falhou(chave string, agora time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.falhas[chave] = append(l.recentes(chave, agora), agora)
}

func (l *limitador) limpar(chave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.falhas, chave)
}

// recentes devolve as falhas dentro da janela e esquece as antigas. Chamado com o mutex bloqueado.
func (l *limitador) recentes(chave string, agora time.Time) []time.Time {
	var dentro []time.Time
	for _, t := range l.falhas[chave] {
		if agora.Sub(t) < l.janela {
			dentro = append(dentro, t)
		}
	}
	if len(dentro) == 0 {
		delete(l.falhas, chave)
	} else {
		l.falhas[chave] = dentro
	}
	return dentro
}
