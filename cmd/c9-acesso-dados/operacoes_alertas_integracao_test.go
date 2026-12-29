//go:build integracao

package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Tudo o que estes testes gravam tem regra_id a começar por T32_ e alerta_id por T32-.
func prepararT32(t *testing.T) *Executor {
	t.Helper()
	db := bdDeTeste(t)
	limpar := func() {
		db.Exec(`DELETE FROM indicadores.alerta_emitido WHERE alerta_id LIKE 'T32-%'`)
		db.Exec(`DELETE FROM indicadores.regra_alerta WHERE regra_id LIKE 'T32\_%'`)
	}
	limpar()
	t.Cleanup(limpar)
	return executorReal(t, db)
}

var t0T32 = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func TestRegraGravarVersoesEConflito(t *testing.T) {
	e := prepararT32(t)
	op, lim := ">=", 90.0
	regra := acessobd.RegraAlerta{RegraID: "T32_OCUPACAO", Nome: "Ocupação alta", Tipo: acessobd.RegraLimiar, Metrica: "taxa_ocupacao",
		Operador: &op, Limiar: &lim, DuracaoS: 120, Severidade: mensagens.SeveridadeAviso, Ativa: true}
	gravar := func(versao int) mensagens.RespostaBD {
		return chamar(t, e, "indicadores.gravar_regra", acessobd.GravarRegraParams{Regra: regra, VersaoEsperada: versao, Utilizador: "gestor1", Agora: t0T32})
	}
	esperarSucesso(t, gravar(0))
	esperarCodigo(t, gravar(0), mensagens.CodigoConflito) // alguém já gravou a versão 1
	lim = 95
	r := esperarSucesso(t, gravar(1))
	var v2 acessobd.RegraAlerta
	json.Unmarshal(r.Dados, &v2)
	if v2.Versao != 2 || *v2.Limiar != 95 || v2.CriadaPor != "gestor1" {
		t.Fatalf("versão 2: %+v", v2)
	}

	var lista []acessobd.RegraAlerta
	json.Unmarshal(esperarSucesso(t, chamar(t, e, "indicadores.listar_regras", struct{}{})).Dados, &lista)
	var vista *acessobd.RegraAlerta
	for i := range lista {
		if lista[i].RegraID == "T32_OCUPACAO" {
			vista = &lista[i]
		}
	}
	if vista == nil || vista.Versao != 2 || *vista.Limiar != 95 || *vista.Operador != ">=" || vista.Ambito != nil {
		t.Fatalf("listar devolve a última versão: %+v", vista)
	}

	evento := acessobd.RegraAlerta{RegraID: "T32_EVENTO", Nome: "x", Tipo: acessobd.RegraEvento, Metrica: "alocacao.CONFLITO",
		Operador: &op, Severidade: mensagens.SeveridadeInfo, Ativa: true}
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_regra", acessobd.GravarRegraParams{Regra: evento, Utilizador: "g", Agora: t0T32}),
		mensagens.CodigoInvalido)
}

func TestAlertaCicloDeVida(t *testing.T) {
	e := prepararT32(t)
	al := mensagens.Alerta{AlertaID: "T32-A1", RegraID: "CONFLITO_CAIS", RegraVersao: 1, Severidade: mensagens.SeveridadeCritico,
		Referencia: "ESPACO:CAIS03", Titulo: "Conflito no CAIS03", Descricao: "CAIS03 ocupado sem reserva",
		Estado: mensagens.AlertaAtivo, EmitidoEm: t0T32, AlteradoEm: t0T32}
	esperarSucesso(t, chamar(t, e, "indicadores.gravar_alerta", al))
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_alerta", al), mensagens.CodigoDuplicado)

	abertos := func() int {
		var l []mensagens.Alerta
		json.Unmarshal(esperarSucesso(t, chamar(t, e, "indicadores.listar_alertas_abertos", struct{}{})).Dados, &l)
		n := 0
		for _, a := range l {
			if a.AlertaID == "T32-A1" {
				n++
			}
		}
		return n
	}
	if abertos() != 1 {
		t.Fatal("o alerta ATIVO tem de estar nos abertos")
	}
	quem := "gestor1"
	reconhecer := acessobd.AtualizarAlertaParams{AlertaID: "T32-A1", DeEstado: mensagens.AlertaAtivo, Estado: mensagens.AlertaReconhecido,
		ReconhecidoPor: &quem, Em: t0T32.Add(time.Minute)}
	r := esperarSucesso(t, chamar(t, e, "indicadores.atualizar_alerta", reconhecer))
	var depois mensagens.Alerta
	json.Unmarshal(r.Dados, &depois)
	if depois.Estado != mensagens.AlertaReconhecido || !depois.AlteradoEm.Equal(t0T32.Add(time.Minute)) || depois.Titulo != al.Titulo {
		t.Fatalf("reconhecido: %+v", depois)
	}
	esperarCodigo(t, chamar(t, e, "indicadores.atualizar_alerta", reconhecer), mensagens.CodigoConflito) // duas vezes
	if abertos() != 1 {
		t.Fatal("RECONHECIDO continua aberto")
	}
	esperarSucesso(t, chamar(t, e, "indicadores.atualizar_alerta", acessobd.AtualizarAlertaParams{AlertaID: "T32-A1",
		DeEstado: mensagens.AlertaReconhecido, Estado: mensagens.AlertaResolvido, Em: t0T32.Add(2 * time.Minute)}))
	if abertos() != 0 {
		t.Fatal("RESOLVIDO já não está aberto")
	}
	esperarCodigo(t, chamar(t, e, "indicadores.atualizar_alerta", acessobd.AtualizarAlertaParams{AlertaID: "T32-NAO",
		DeEstado: mensagens.AlertaAtivo, Estado: mensagens.AlertaResolvido, Em: t0T32}), mensagens.CodigoNaoEncontrado)
	esperarCodigo(t, chamar(t, e, "indicadores.atualizar_alerta", acessobd.AtualizarAlertaParams{AlertaID: "T32-A1",
		DeEstado: mensagens.AlertaResolvido, Estado: mensagens.AlertaAtivo, Em: t0T32}), mensagens.CodigoInvalido)
}
