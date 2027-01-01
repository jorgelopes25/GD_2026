//go:build integracao

package main

import (
	"encoding/json"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func espacoDeTeste(id string) acessobd.EspacoTopologia {
	comp := 15.0
	return acessobd.EspacoTopologia{EspacoID: id, Tipo: mensagens.EspacoCais, Designacao: "Teste", Zona: "NORTE",
		Capacidade: 1, ComprimentoMaxM: &comp, TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano},
		EstadoOperacional: mensagens.OperacionalAtivo}
}

func TestGravarEspacoCriaEEditaComControloDeVersao(t *testing.T) {
	e, _ := prepararT17(t)
	espaco := espacoDeTeste(prefixoT17 + "CAIS-V")

	r := esperarSucesso(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco), VersaoEsperada: 0}))
	var criado acessobd.EspacoTopologia
	json.Unmarshal(r.Dados, &criado)
	if criado.Versao != 1 {
		t.Fatalf("versão ao criar = %d; esperado 1", criado.Versao)
	}

	espaco.Designacao = "Editado"
	r = esperarSucesso(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco), VersaoEsperada: 1}))
	json.Unmarshal(r.Dados, &criado)
	if criado.Versao != 2 {
		t.Fatalf("versão após editar = %d; esperado 2", criado.Versao)
	}

	// Quem editou com a versão 1 já não tem a versão atual: CONFLITO e nada muda.
	espaco.Designacao = "Perdido"
	esperarCodigo(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco), VersaoEsperada: 1}), mensagens.CodigoConflito)

	// Criar outra vez o mesmo ID: DUPLICADO.
	esperarCodigo(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espacoDeTeste(prefixoT17+"CAIS-V")), VersaoEsperada: 0}), mensagens.CodigoDuplicado)
}

func TestGravarFonteComEspacoInexistenteEInvalido(t *testing.T) {
	e, _ := prepararT17(t)
	fonte := acessobd.FonteTopologia{FonteID: prefixoT17 + "SENSOR-X", TipoFonte: mensagens.FonteSensorVaga,
		EspacoID: prefixoT17 + "NAO-EXISTE", Ativa: true}
	esperarCodigo(t, chamar(t, e, "topologia.gravar_fonte", acessobd.GravarParams{Elemento: mustJSON(t, fonte), VersaoEsperada: 0}), mensagens.CodigoInvalido)
}

func TestRemoverEspacoComFonteEConflitoEDepoisRemove(t *testing.T) {
	e, _ := prepararT17(t)
	espaco := espacoDeTeste(prefixoT17 + "CAIS-R")
	esperarSucesso(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco)}))
	fonte := acessobd.FonteTopologia{FonteID: prefixoT17 + "SENSOR-R", TipoFonte: mensagens.FonteSensorVaga, EspacoID: espaco.EspacoID, Ativa: true}
	esperarSucesso(t, chamar(t, e, "topologia.gravar_fonte", acessobd.GravarParams{Elemento: mustJSON(t, fonte)}))

	esperarCodigo(t, chamar(t, e, "topologia.remover_elemento", acessobd.RemoverParams{
		Tipo: mensagens.ElementoEspaco, ID: espaco.EspacoID, VersaoEsperada: 1}), mensagens.CodigoConflito)

	esperarSucesso(t, chamar(t, e, "topologia.remover_elemento", acessobd.RemoverParams{
		Tipo: mensagens.ElementoFonte, ID: fonte.FonteID, VersaoEsperada: 1}))
	esperarSucesso(t, chamar(t, e, "topologia.remover_elemento", acessobd.RemoverParams{
		Tipo: mensagens.ElementoEspaco, ID: espaco.EspacoID, VersaoEsperada: 1}))
}

func TestAtribuicoesAtivasContamSoAsQueOcupam(t *testing.T) {
	e, db := prepararT17(t)
	espaco := espacoDeTeste(prefixoT17 + "CAIS-A")
	esperarSucesso(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco)}))

	// Uma escala e duas atribuições no espaço: uma ATIVA (conta) e uma TERMINADA (não conta).
	if _, err := db.Exec(`INSERT INTO alocacao.escala (servico_id, tipo_viatura, comprimento_m, chegada_prevista, partida_prevista, recebida_em)
	    VALUES (?, 'URBANO', 12, '2026-12-18 09:00:00.000', '2026-12-18 09:30:00.000', '2026-12-18 08:00:00.000')`, prefixoT17+"S1"); err != nil {
		t.Fatal(err)
	}
	for _, est := range []string{"ATIVA", "TERMINADA"} {
		if _, err := db.Exec(`INSERT INTO alocacao.atribuicao (atribuicao_id, servico_id, espaco_id, inicio_previsto, fim_previsto, estado, decidido_por, decidido_em, criada_em, atualizada_em)
		    VALUES (?, ?, ?, '2026-12-18 09:00:00.000', '2026-12-18 09:30:00.000', ?, 'teste', '2026-12-18 08:00:00.000', '2026-12-18 08:00:00.000', '2026-12-18 08:00:00.000')`,
			prefixoT17+"A-"+est, prefixoT17+"S1", espaco.EspacoID, est); err != nil {
			t.Fatal(err)
		}
	}
	r := esperarSucesso(t, chamar(t, e, "topologia.atribuicoes_ativas_no_espaco", acessobd.IdParams{EspacoID: espaco.EspacoID}))
	var c acessobd.ContagemResultado
	json.Unmarshal(r.Dados, &c)
	if c.N != 1 {
		t.Fatalf("atribuições ativas = %d; esperado 1", c.N)
	}
}

func TestListarTopologiaInclui(t *testing.T) {
	e, _ := prepararT17(t)
	espaco := espacoDeTeste(prefixoT17 + "CAIS-L")
	esperarSucesso(t, chamar(t, e, "topologia.gravar_espaco", acessobd.GravarParams{Elemento: mustJSON(t, espaco)}))
	r := esperarSucesso(t, chamar(t, e, "topologia.listar", map[string]any{}))
	var topo acessobd.TopologiaCompleta
	json.Unmarshal(r.Dados, &topo)
	for _, x := range topo.Espacos {
		if x.EspacoID == espaco.EspacoID {
			if len(x.TiposViatura) != 1 || x.ComprimentoMaxM == nil {
				t.Fatalf("espaço listado sem os campos gravados: %+v", x)
			}
			return
		}
	}
	t.Fatal("o espaço gravado não aparece em topologia.listar")
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
