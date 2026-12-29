//go:build integracao

package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Os serviços de teste começam por "T26-" e as datas são de 2001, para se apagarem sem tocar nos reais.
var instanteT26 = time.Date(2001, 1, 1, 10, 0, 0, 0, time.UTC)

func escalaT26(id string, chegadaMin int, preferido string) mensagens.Escala {
	p := preferido
	return mensagens.Escala{ServicoID: id, TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12, EspacoPreferido: &p,
		ChegadaPrevista: instanteT26.Add(time.Duration(chegadaMin) * time.Minute),
		PartidaPrevista: instanteT26.Add(time.Duration(chegadaMin+10) * time.Minute), RecebidaEm: instanteT26}
}

func TestAlocacaoEscalas(t *testing.T) {
	e, db := prepararT33(t)
	limpar := func() {
		db.Exec(`DELETE FROM alocacao.atribuicao WHERE servico_id LIKE 'T26-%'`)
		db.Exec(`DELETE FROM alocacao.escala WHERE servico_id LIKE 'T26-%'`)
	}
	limpar()
	t.Cleanup(limpar)

	esperarSucesso(t, chamar(t, e, "alocacao.gravar_escala", escalaT26("T26-S1", 0, "CAIS03")))
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_escala", escalaT26("T26-S2", 30, "CAIS04")))
	// Upsert: a segunda versão de S1 substitui a primeira.
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_escala", escalaT26("T26-S1", 5, "CAIS05")))

	ate := instanteT26.Add(20 * time.Minute)
	r := esperarSucesso(t, chamar(t, e, "alocacao.listar_escalas", acessobd.ListarEscalasParams{Desde: instanteT26, Ate: &ate}))
	var lista []mensagens.Escala
	if err := json.Unmarshal(r.Dados, &lista); err != nil {
		t.Fatal(err)
	}
	if len(lista) != 1 || lista[0].ServicoID != "T26-S1" || *lista[0].EspacoPreferido != "CAIS05" ||
		!lista[0].ChegadaPrevista.Equal(instanteT26.Add(5*time.Minute)) || lista[0].ComprimentoM != 12 {
		t.Fatalf("escalas: %+v", lista)
	}

	invalida := escalaT26("T26-S3", 0, "CAIS03")
	invalida.PartidaPrevista = invalida.ChegadaPrevista
	esperarCodigo(t, chamar(t, e, "alocacao.gravar_escala", invalida), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "alocacao.listar_escalas", acessobd.ListarEscalasParams{}), mensagens.CodigoInvalido)
}

func TestAlocacaoAtribuicoes(t *testing.T) {
	e, db := prepararT33(t)
	limpar := func() {
		db.Exec(`DELETE FROM alocacao.atribuicao WHERE servico_id LIKE 'T26-%'`)
		db.Exec(`DELETE FROM alocacao.escala WHERE servico_id LIKE 'T26-%'`)
	}
	limpar()
	t.Cleanup(limpar)
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_escala", escalaT26("T26-S1", 0, "CAIS03")))

	a := mensagens.Atribuicao{AtribuicaoID: "T26-A1", ServicoID: "T26-S1", EspacoID: "CAIS03",
		InicioPrevisto: instanteT26, FimPrevisto: instanteT26.Add(10 * time.Minute), Estado: mensagens.AtribuicaoAtiva,
		Motivo: "preferido", DecididoPor: "SISTEMA", DecididoEm: instanteT26}
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_atribuicao", a))
	esperarCodigo(t, chamar(t, e, "alocacao.gravar_atribuicao", a), mensagens.CodigoDuplicado)

	sem := a
	sem.AtribuicaoID, sem.ServicoID = "T26-A2", "T26-NAO-EXISTE"
	r := chamar(t, e, "alocacao.gravar_atribuicao", sem)
	if r.Sucesso {
		t.Fatal("atribuição de um serviço sem escala devia falhar (chave estrangeira)")
	}

	// ATIVA → EM_CURSO com o estado certo; repetir dá CONFLITO; id que não existe dá NAO_ENCONTRADO.
	ocupado := instanteT26.Add(time.Minute)
	params := acessobd.AtualizarAtribuicaoParams{AtribuicaoID: "T26-A1", Estado: mensagens.AtribuicaoEmCurso,
		EstadoEsperado: mensagens.AtribuicaoAtiva, OcupadoDesde: &ocupado, Agora: ocupado}
	r = esperarSucesso(t, chamar(t, e, "alocacao.atualizar_atribuicao", params))
	var depois mensagens.Atribuicao
	if err := json.Unmarshal(r.Dados, &depois); err != nil {
		t.Fatal(err)
	}
	if depois.Estado != mensagens.AtribuicaoEmCurso || depois.OcupadoDesde == nil || !depois.OcupadoDesde.Equal(ocupado) ||
		depois.Motivo != "preferido" || depois.DecididoPor != "SISTEMA" {
		t.Fatalf("depois de atualizar: %+v", depois)
	}
	esperarCodigo(t, chamar(t, e, "alocacao.atualizar_atribuicao", params), mensagens.CodigoConflito)
	params.AtribuicaoID = "T26-NAO-EXISTE"
	esperarCodigo(t, chamar(t, e, "alocacao.atualizar_atribuicao", params), mensagens.CodigoNaoEncontrado)

	// Listar por estados: EM_CURSO aparece, ATIVA não.
	desde := instanteT26
	r = esperarSucesso(t, chamar(t, e, "alocacao.listar_atribuicoes", acessobd.ListarAtribuicoesParams{
		Estados: []mensagens.EstadoAtribuicao{mensagens.AtribuicaoProposta, mensagens.AtribuicaoEmCurso}, Desde: &desde}))
	var lista []mensagens.Atribuicao
	if err := json.Unmarshal(r.Dados, &lista); err != nil {
		t.Fatal(err)
	}
	encontrada := false
	for _, x := range lista {
		if x.AtribuicaoID == "T26-A1" {
			encontrada = true
		}
		if x.Estado != mensagens.AtribuicaoProposta && x.Estado != mensagens.AtribuicaoEmCurso {
			t.Errorf("estado fora do filtro: %+v", x)
		}
	}
	if !encontrada {
		t.Fatalf("T26-A1 (EM_CURSO) não veio na lista: %+v", lista)
	}
	r = esperarSucesso(t, chamar(t, e, "alocacao.listar_atribuicoes", acessobd.ListarAtribuicoesParams{
		Estados: []mensagens.EstadoAtribuicao{mensagens.AtribuicaoAtiva}, Desde: &desde}))
	if err := json.Unmarshal(r.Dados, &lista); err != nil {
		t.Fatal(err)
	}
	for _, x := range lista {
		if x.AtribuicaoID == "T26-A1" {
			t.Fatalf("T26-A1 já não está ATIVA: %+v", x)
		}
	}
	esperarCodigo(t, chamar(t, e, "alocacao.listar_atribuicoes", acessobd.ListarAtribuicoesParams{}), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "alocacao.listar_atribuicoes", acessobd.ListarAtribuicoesParams{
		Estados: []mensagens.EstadoAtribuicao{"ATIVA,EM_CURSO"}}), mensagens.CodigoInvalido)
}
