//go:build integracao

package main

// Testes contra o MySQL de simulação do Compose. Correm com: go test -tags=integracao ./cmd/c7-simulacao/...
// Variáveis: MYSQL_DSN_SIMULACAO (ou C7_DB_PASSWORD, com o DSN por omissão).

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
)

func TestRepositorioMySQL(t *testing.T) {
	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	r, err := NovoRepositorioMySQL(ctx, config.Texto("MYSQL_DSN_SIMULACAO",
		"c7:"+config.Texto("C7_DB_PASSWORD", "")+"@tcp(localhost:3307)/simulacao?parseTime=true&loc=UTC"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Fechar()
	limpar := func() {
		r.db.Exec(`DELETE FROM simulacao.resultado WHERE cenario_id LIKE 'T35%'`)
		r.db.Exec(`DELETE FROM simulacao.cenario WHERE cenario_id LIKE 'T35%'`)
		r.db.Exec(`DELETE FROM simulacao.cenario_referencia WHERE referencia_id LIKE 'T35%'`)
	}
	limpar()
	defer limpar()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	ref := Referencia{ReferenciaID: "T35REF", Nome: "Manhã de ação", CriadaEm: t0, Fotografia: fotoGrande(), Posicoes: Posicoes{"estado": {0: 12, 1: -1}}}
	ok(r.GravarReferencia(ctx, ref))
	if err := r.GravarReferencia(ctx, ref); !errors.Is(err, errConflito) {
		t.Errorf("referência repetida: %v", err)
	}
	lida, err := r.ObterReferencia(ctx, "T35REF")
	ok(err)
	if lida.Nome != ref.Nome || !lida.CriadaEm.Equal(t0) || !reflect.DeepEqual(lida.Posicoes, ref.Posicoes) {
		t.Errorf("referência lida: %+v", lida)
	}
	if _, err := r.ObterReferencia(ctx, "T35NADA"); !errors.Is(err, errNaoEncontrado) {
		t.Errorf("referência inexistente: %v", err)
	}

	p := params(func(p *Parametros) { p.Duracao, p.MultiplicadorChegadas = Duracao(4*time.Hour), 1.7 })
	novo := func(id string, versao int) Cenario {
		return Cenario{CenarioID: id, Nome: "Cheio", Versao: versao, ReferenciaID: "T35REF", Semente: -7, Parametros: p, Estado: estadoCriado, CriadoPor: "ana", CriadoEm: t0}
	}
	ok(r.GravarCenario(ctx, novo("T35A", 1)))
	ok(r.GravarCenario(ctx, novo("T35A-v2", 2)))
	ok(r.GravarCenario(ctx, novo("T35AB", 9))) // outra família, com o mesmo começo
	if v, err := r.UltimaVersao(ctx, "T35A"); err != nil || v != 2 {
		t.Errorf("última versão = %d (%v)", v, err)
	}
	c, err := r.ObterCenario(ctx, "T35A")
	ok(err)
	if !reflect.DeepEqual(c, novo("T35A", 1)) {
		t.Errorf("cenário lido: %+v", c)
	}

	ok(r.IniciarExecucao(ctx, "T35A"))
	if err := r.IniciarExecucao(ctx, "T35A"); !errors.Is(err, errConflito) {
		t.Errorf("execução repetida: %v", err)
	}
	if err := r.IniciarExecucao(ctx, "T35NADA"); !errors.Is(err, errNaoEncontrado) {
		t.Errorf("execução inexistente: %v", err)
	}
	// RNF11 com o caminho completo: a fotografia lida da base de dados dá as mesmas métricas, e as gravadas também.
	antes, depois := Simular(ref.Fotografia, p, -7), Simular(lida.Fotografia, p, -7)
	id1, err := r.ConcluirExecucao(ctx, "T35A", ref.Posicoes, antes, t0.Add(time.Minute))
	ok(err)
	ok(r.IniciarExecucao(ctx, "T35A"))
	id2, err := r.ConcluirExecucao(ctx, "T35A", ref.Posicoes, depois, t0.Add(2*time.Minute))
	ok(err)
	var distintos int
	ok(r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT CAST(resultados AS CHAR)) FROM simulacao.resultado WHERE cenario_id = 'T35A'`).Scan(&distintos))
	if distintos != 1 || id2 <= id1 {
		t.Errorf("resultados distintos: %d, esperado 1 (ids %d e %d)", distintos, id1, id2)
	}
	lista, err := r.ListarCenarios(ctx, "T35REF")
	ok(err)
	if len(lista) != 3 {
		t.Fatalf("lista: %d cenários", len(lista))
	}
	for _, c := range lista {
		if (c.CenarioID == "T35A") != (c.Resultado != nil) {
			t.Errorf("%s com resultado %+v", c.CenarioID, c.Resultado)
		}
		if c.Resultado != nil {
			a, _ := json.Marshal(antes)
			b, _ := json.Marshal(c.Resultado.Metricas)
			if c.Estado != estadoConcluido || c.Resultado.ResultadoID != id2 || string(a) != string(b) {
				t.Errorf("resultado: %+v, esperado %s", c.Resultado, a)
			}
		}
	}

	ok(r.IniciarExecucao(ctx, "T35A-v2"))
	ok(r.FalharExecucao(ctx, "T35A-v2"))
	if c, _ := r.ObterCenario(ctx, "T35A-v2"); c.Estado != estadoFalhado {
		t.Errorf("estado %s, esperado FALHADO", c.Estado)
	}
}
