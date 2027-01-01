//go:build integracao

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestAplicarProjecoesECarregarERemover(t *testing.T) {
	e, _ := prepararT17(t)
	chave := prefixoT17 + "ALR-1"
	esperarSucesso(t, chamar(t, e, "leitura.aplicar_projecoes", acessobd.AplicarProjecoesParams{
		Projecoes: []acessobd.Projecao{{Tipo: "ALERTA", Chave: chave, Dados: json.RawMessage(`{"x":1}`), AtualizadoEm: instante}},
		Posicoes:  []acessobd.PosicaoTopico{{Topico: prefixoT17 + "top", Particao: 0, Posicao: 7}},
	}))
	r := esperarSucesso(t, chamar(t, e, "leitura.carregar", acessobd.CarregarParams{Tipos: []string{"ALERTA"}}))
	var c acessobd.CarregarResultado
	json.Unmarshal(r.Dados, &c)
	if !contemProjecao(c, chave) {
		t.Fatalf("a projeção gravada não foi carregada: %+v", c.Projecoes)
	}

	esperarSucesso(t, chamar(t, e, "leitura.aplicar_projecoes", acessobd.AplicarProjecoesParams{
		Projecoes: []acessobd.Projecao{{Tipo: "ALERTA", Chave: chave, Remover: true, AtualizadoEm: instante}}}))
	r = esperarSucesso(t, chamar(t, e, "leitura.carregar", acessobd.CarregarParams{Tipos: []string{"ALERTA"}}))
	json.Unmarshal(r.Dados, &c)
	if contemProjecao(c, chave) {
		t.Fatal("a projeção removida continua a aparecer")
	}
	esperarCodigo(t, chamar(t, e, "leitura.carregar", acessobd.CarregarParams{Tipos: []string{"nao_existe"}}), mensagens.CodigoInvalido)
}

func contemProjecao(c acessobd.CarregarResultado, chave string) bool {
	for _, p := range c.Projecoes {
		if p.Chave == chave {
			return true
		}
	}
	return false
}

func TestUtilizadorCriarDuplicadoEObter(t *testing.T) {
	e, _ := prepararT17(t)
	nome := prefixoT17 + "user"
	esperarSucesso(t, chamar(t, e, "leitura.criar_utilizador", acessobd.CriarUtilizadorParams{Utilizador: nome, Hash: "h", Papel: "GESTOR"}))
	esperarCodigo(t, chamar(t, e, "leitura.criar_utilizador", acessobd.CriarUtilizadorParams{Utilizador: nome, Hash: "h", Papel: "GESTOR"}), mensagens.CodigoDuplicado)
	esperarCodigo(t, chamar(t, e, "leitura.criar_utilizador", acessobd.CriarUtilizadorParams{Utilizador: prefixoT17 + "x", Hash: "h", Papel: "ADMIN"}), mensagens.CodigoInvalido)

	r := esperarSucesso(t, chamar(t, e, "leitura.obter_utilizador", acessobd.UtilizadorParams{Utilizador: nome}))
	var u acessobd.Utilizador
	json.Unmarshal(r.Dados, &u)
	if u.Papel != "GESTOR" || u.HashPalavraPasse != "h" {
		t.Fatalf("utilizador = %+v", u)
	}
	esperarCodigo(t, chamar(t, e, "leitura.obter_utilizador", acessobd.UtilizadorParams{Utilizador: prefixoT17 + "fantasma"}), mensagens.CodigoNaoEncontrado)
	esperarSucesso(t, chamar(t, e, "leitura.contar_utilizadores", map[string]any{}))
}

func TestSessaoCriarTocarTerminarEExpirar(t *testing.T) {
	e, _ := prepararT17(t)
	utilizador := prefixoT17 + "sessao"
	esperarSucesso(t, chamar(t, e, "leitura.criar_utilizador", acessobd.CriarUtilizadorParams{Utilizador: utilizador, Hash: "h", Papel: "CONSULTA"}))
	hash := strings.Repeat("a", 64)
	agora := time.Now().UTC()
	esperarSucesso(t, chamar(t, e, "leitura.criar_sessao", acessobd.CriarSessaoParams{TokenHash: hash, Utilizador: utilizador, ExpiraEm: agora.Add(time.Hour)}))

	esperarSucesso(t, chamar(t, e, "leitura.tocar_sessao", acessobd.TocarSessaoParams{TokenHash: hash, Agora: agora, NovaExpiracao: agora.Add(2 * time.Hour)}))
	esperarSucesso(t, chamar(t, e, "leitura.terminar_sessao", acessobd.TokenParams{TokenHash: hash}))
	esperarCodigo(t, chamar(t, e, "leitura.tocar_sessao", acessobd.TocarSessaoParams{TokenHash: hash, Agora: agora, NovaExpiracao: agora.Add(2 * time.Hour)}), mensagens.CodigoNaoEncontrado)

	// Uma sessão já expirada também não se renova.
	expirada := strings.Repeat("b", 64)
	esperarSucesso(t, chamar(t, e, "leitura.criar_sessao", acessobd.CriarSessaoParams{TokenHash: expirada, Utilizador: utilizador, ExpiraEm: agora.Add(-time.Minute)}))
	esperarCodigo(t, chamar(t, e, "leitura.tocar_sessao", acessobd.TocarSessaoParams{TokenHash: expirada, Agora: agora, NovaExpiracao: agora.Add(time.Hour)}), mensagens.CodigoNaoEncontrado)
}

func TestAuditoriaRegistaEConcluiUmaVez(t *testing.T) {
	e, _ := prepararT17(t)
	corr := prefixoT17 + "corr"
	r := esperarSucesso(t, chamar(t, e, "leitura.registar_auditoria", acessobd.RegistarAuditoriaParams{
		CorrelacaoID: corr, Utilizador: "teste", Comando: "topologia.listar", Parametros: json.RawMessage(`{}`)}))
	var a acessobd.AuditoriaResultado
	json.Unmarshal(r.Dados, &a)
	if a.AuditoriaID == 0 {
		t.Fatal("o registo de auditoria devia ter um identificador")
	}
	esperarSucesso(t, chamar(t, e, "leitura.concluir_auditoria", acessobd.ConcluirAuditoriaParams{CorrelacaoID: corr, Sucesso: true}))
	esperarCodigo(t, chamar(t, e, "leitura.concluir_auditoria", acessobd.ConcluirAuditoriaParams{CorrelacaoID: corr, Sucesso: true}), mensagens.CodigoNaoEncontrado)
}
