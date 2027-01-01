//go:build integracao

package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Os atuadores de teste começam por "T28-" (no CAIS01, que existe na topologia de referência) e as datas são de 2001.
func TestSinalizacaoOutbox(t *testing.T) {
	e, db := prepararT33(t)
	limpar := func() {
		db.Exec(`DELETE FROM alocacao.comando_sinalizacao WHERE atuador_id LIKE 'T28-%'`)
		db.Exec(`DELETE FROM topologia.atuador WHERE atuador_id LIKE 'T28-%'`)
		db.Exec(`DELETE FROM alocacao.atribuicao WHERE servico_id LIKE 'T28-%'`)
		db.Exec(`DELETE FROM alocacao.escala WHERE servico_id LIKE 'T28-%'`)
	}
	limpar()
	t.Cleanup(limpar)
	if _, err := db.Exec(`INSERT INTO topologia.atuador (atuador_id, tipo, espaco_id, ativo) VALUES
		('T28-A', 'SINALIZACAO', 'CAIS01', TRUE), ('T28-INATIVO', 'SINALIZACAO', 'CAIS01', FALSE)`); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2001, 1, 1, 10, 0, 0, 0, time.UTC)
	p := escalaT26("T28-S1", 0, "CAIS01")
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_escala", p))
	esperarSucesso(t, chamar(t, e, "alocacao.gravar_atribuicao", mensagens.Atribuicao{AtribuicaoID: "T28-AT1", ServicoID: "T28-S1",
		EspacoID: "CAIS01", InicioPrevisto: t0, FimPrevisto: t0.Add(10 * time.Minute), Estado: mensagens.AtribuicaoAtiva,
		DecididoPor: "SISTEMA", DecididoEm: t0}))

	gravar := func(estado mensagens.EstadoSinalizacao, causa *string, em time.Time) acessobd.ComandoSinalizacao {
		t.Helper()
		r := esperarSucesso(t, chamar(t, e, "alocacao.gravar_comando_sinalizacao", acessobd.GravarComandoSinalizacaoParams{
			AtuadorID: "T28-A", EstadoDesejado: estado, CausaTipo: acessobd.CausaAtribuicao, CausaRef: causa, EmitidoEm: em, ValidadeS: 60}))
		var c acessobd.ComandoSinalizacao
		if err := json.Unmarshal(r.Dados, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	pendentes := func(agora time.Time) []acessobd.ComandoSinalizacao {
		t.Helper()
		r := esperarSucesso(t, chamar(t, e, "alocacao.listar_comandos_pendentes", acessobd.ListarComandosPendentesParams{Agora: agora}))
		var l []acessobd.ComandoSinalizacao
		if err := json.Unmarshal(r.Dados, &l); err != nil {
			t.Fatal(err)
		}
		var meus []acessobd.ComandoSinalizacao
		for _, c := range l {
			if c.AtuadorID == "T28-A" {
				meus = append(meus, c)
			}
		}
		return meus
	}

	ref := "T28-AT1"
	c1 := gravar(mensagens.SinalAtribuido, &ref, t0)
	if c1.ComandoID != "T28-A-1" || c1.Versao != 1 || c1.Texto != "T28-S1" || c1.Estado != mensagens.ComandoPendente || !c1.MaisRecente {
		t.Fatalf("primeiro comando: %+v", c1)
	}
	if l := pendentes(t0); len(l) != 1 || l[0].ComandoID != "T28-A-1" {
		t.Fatalf("por publicar: %+v", l)
	}
	esperarSucesso(t, chamar(t, e, "alocacao.marcar_comando_publicado", acessobd.MarcarComandoPublicadoParams{ComandoID: c1.ComandoID, Agora: t0}))
	if l := pendentes(t0.Add(30 * time.Second)); len(l) != 0 {
		t.Fatalf("publicado há 30 s não está pendente: %+v", l)
	}
	if l := pendentes(t0.Add(61 * time.Second)); len(l) != 1 {
		t.Fatalf("publicado há mais do que a validade devia voltar: %+v", l)
	}

	c2 := gravar(mensagens.SinalOcupado, nil, t0.Add(time.Minute))
	if c2.ComandoID != "T28-A-2" || c2.Texto != "" {
		t.Fatalf("segundo comando: %+v", c2)
	}
	// A confirmação da versão 1 já é antiga: ignorada.
	lido := mensagens.SinalAtribuido
	r := esperarSucesso(t, chamar(t, e, "alocacao.atualizar_comando", acessobd.AtualizarComandoParams{ComandoID: c1.ComandoID, Versao: 1,
		Resultado: mensagens.ComandoConfirmado, EstadoLido: &lido, LatenciaMs: 12, ConfirmadoEm: t0.Add(2 * time.Minute), MaxTentativas: 3}))
	var u acessobd.ComandoAtualizado
	json.Unmarshal(r.Dados, &u)
	if u.Aplicada {
		t.Fatalf("confirmação de versão antiga aplicada: %+v", u)
	}
	esperarSucesso(t, chamar(t, e, "alocacao.marcar_comando_expirado", acessobd.MarcarComandoExpiradoParams{ComandoID: c1.ComandoID}))
	esperarCodigo(t, chamar(t, e, "alocacao.marcar_comando_expirado", acessobd.MarcarComandoExpiradoParams{ComandoID: c1.ComandoID}), mensagens.CodigoConflito)

	// FALHADO dentro da validade: nova tentativa, até 3 envios.
	falhar := func() acessobd.ComandoAtualizado {
		t.Helper()
		r := esperarSucesso(t, chamar(t, e, "alocacao.atualizar_comando", acessobd.AtualizarComandoParams{ComandoID: c2.ComandoID, Versao: 2,
			Resultado: mensagens.ComandoFalhado, ConfirmadoEm: t0.Add(70 * time.Second), MaxTentativas: 3}))
		var u acessobd.ComandoAtualizado
		if err := json.Unmarshal(r.Dados, &u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	if u := falhar(); !u.Reenviar || u.Comando.Tentativas != 1 || u.Comando.Estado != mensagens.ComandoPendente || u.Comando.PublicadoEm != nil {
		t.Fatalf("primeira falha: %+v", u)
	}
	if u := falhar(); !u.Reenviar || u.Comando.Tentativas != 2 {
		t.Fatalf("segunda falha: %+v", u)
	}
	if u := falhar(); u.Reenviar || u.Comando.Estado != mensagens.ComandoFalhado {
		t.Fatalf("terceira falha devia ficar FALHADO: %+v", u)
	}

	c3 := gravar(mensagens.SinalLivre, nil, t0.Add(3*time.Minute))
	r = esperarSucesso(t, chamar(t, e, "alocacao.atualizar_comando", acessobd.AtualizarComandoParams{ComandoID: c3.ComandoID, Versao: 3,
		Resultado: mensagens.ComandoConfirmado, EstadoLido: &lido, LatenciaMs: 40, ConfirmadoEm: t0.Add(3 * time.Minute), MaxTentativas: 3}))
	json.Unmarshal(r.Dados, &u)
	if !u.Aplicada || u.Comando.Estado != mensagens.ComandoConfirmado {
		t.Fatalf("confirmação: %+v", u)
	}
	r = esperarSucesso(t, chamar(t, e, "alocacao.listar_ultimos_comandos", map[string]any{}))
	var ult []acessobd.ComandoSinalizacao
	json.Unmarshal(r.Dados, &ult)
	encontrou := false
	for _, c := range ult {
		if c.AtuadorID == "T28-A" {
			encontrou = c.Versao == 3 && c.EstadoDesejado == mensagens.SinalLivre
		}
	}
	if !encontrou {
		t.Fatalf("último comando de T28-A: %+v", ult)
	}

	// RNF12: atuador inativo ou desconhecido não recebe comandos.
	esperarCodigo(t, chamar(t, e, "alocacao.gravar_comando_sinalizacao", acessobd.GravarComandoSinalizacaoParams{AtuadorID: "T28-INATIVO",
		EstadoDesejado: mensagens.SinalLivre, CausaTipo: acessobd.CausaAtribuicao, EmitidoEm: t0, ValidadeS: 60}), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "alocacao.gravar_comando_sinalizacao", acessobd.GravarComandoSinalizacaoParams{AtuadorID: "T28-NAO-HA",
		EstadoDesejado: mensagens.SinalLivre, CausaTipo: acessobd.CausaAtribuicao, EmitidoEm: t0, ValidadeS: 60}), mensagens.CodigoNaoEncontrado)
}
