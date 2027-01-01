//go:build integracao

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Os dados destes testes são de 2001, para não se cruzarem com os de um sistema a correr: a conservação apaga
// identificadores de tudo o que é anterior ao corte.
var t0T34 = time.Date(2001, 1, 10, 10, 0, 0, 0, time.UTC)

const idT34 = "00T34000000000000000000001"

func prepararT34(t *testing.T) (*Executor, *sql.DB) {
	t.Helper()
	db := bdDeTeste(t)
	limpar := func() {
		for _, c := range []string{
			`DELETE FROM estado_virtual.evento_processado WHERE evento_id LIKE 'T34-%'`,
			`DELETE FROM alocacao.escala WHERE servico_id LIKE 'T34-%'`,
			`DELETE FROM indicadores.anomalia_evento WHERE anomalia_uid LIKE 'T34-%'`,
			`DELETE FROM indicadores.indicador_utilizacao WHERE nome LIKE 'T34-%'`,
			`DELETE FROM indicadores.auditoria_exportacao WHERE exportacao_id LIKE '00T34%'`,
			`DELETE FROM indicadores.exportacao WHERE exportacao_id LIKE '00T34%'`,
		} {
			if _, err := db.Exec(c); err != nil {
				t.Fatalf("limpar T34: %v", err)
			}
		}
	}
	limpar()
	t.Cleanup(limpar)
	return executorReal(t, db), db
}

func inserirMovimento(t *testing.T, db *sql.DB, id string, ts time.Time, viatura any) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO estado_virtual.evento_processado
		(evento_id, fonte_id, espaco_id, viatura_id, tipo_evento, estado, ts_evento, recebido_em, topico, particao, posicao)
		VALUES (?, 'T34-F', 'CAIS01', ?, 'OCUPACAO', 'OCUPADO', ?, ?, 'T34', 0, 0)`, id, viatura, ts, ts); err != nil {
		t.Fatal(err)
	}
}

// Sete eventos, vários no mesmo instante, em páginas de 2: nenhum se repete nem falta.
func TestConsultarMovimentosPaginado(t *testing.T) {
	e, db := prepararT34(t)
	for i := range 7 {
		inserirMovimento(t, db, fmt.Sprintf("T34-%d", i), t0T34.Add(time.Duration(i/3)*time.Millisecond), "P-0123456789abcdef")
	}
	inserirMovimento(t, db, "T34-FORA", t0T34.Add(time.Hour), nil)

	p := acessobd.ConsultarExportacaoParams{Desde: t0T34, Ate: t0T34.Add(time.Minute), Limite: 2}
	var ids []string
	for range 10 {
		var pag acessobd.PaginaExportacao[acessobd.LinhaMovimento]
		if err := json.Unmarshal(esperarSucesso(t, chamar(t, e, "exportacao.consultar_movimentos", p)).Dados, &pag); err != nil {
			t.Fatal(err)
		}
		for _, l := range pag.Linhas {
			ids = append(ids, l.EventoID)
		}
		if pag.Proximo == nil {
			break
		}
		p.Depois = pag.Proximo
	}
	if got := fmt.Sprint(ids); got != "[T34-0 T34-1 T34-2 T34-3 T34-4 T34-5 T34-6]" {
		t.Fatalf("eventos = %s", got)
	}
}

func TestConsultarIndicadoresEAnomaliasPaginado(t *testing.T) {
	e, db := prepararT34(t)
	for i := range 3 {
		if _, err := db.Exec(`INSERT INTO indicadores.indicador_utilizacao (nome, ambito, valor, unidade, periodo_inicio, periodo_fim, calculado_em)
			VALUES (?, 'TERMINAL', 12.5, '%', ?, ?, ?)`, fmt.Sprintf("T34-%d", i), t0T34, t0T34, t0T34); err != nil {
			t.Fatal(err)
		}
		esperarSucesso(t, chamar(t, e, "indicadores.gravar_anomalia", acessobd.GravarAnomaliaParams{
			AnomaliaUID: fmt.Sprintf("T34-%d", i), Motivo: "DUPLICADO", DetetadoEm: t0T34, PayloadOriginal: json.RawMessage(`{"a":1}`)}))
	}
	for _, op := range []string{"exportacao.consultar_indicadores", "exportacao.consultar_anomalias"} {
		p := acessobd.ConsultarExportacaoParams{Desde: t0T34, Ate: t0T34, Limite: 2}
		var a, b acessobd.PaginaExportacao[map[string]any]
		json.Unmarshal(esperarSucesso(t, chamar(t, e, op, p)).Dados, &a)
		if len(a.Linhas) != 2 || a.Proximo == nil {
			t.Fatalf("%s: 1.ª página = %+v", op, a)
		}
		p.Depois = a.Proximo
		json.Unmarshal(esperarSucesso(t, chamar(t, e, op, p)).Dados, &b)
		if len(b.Linhas) != 1 || b.Proximo != nil {
			t.Fatalf("%s: 2.ª página = %+v", op, b)
		}
		if _, tem := a.Linhas[0]["payload_original"]; tem {
			t.Errorf("%s devolve o payload_original", op)
		}
	}
}

func TestRegistarExportacaoEDescarga(t *testing.T) {
	e, db := prepararT34(t)
	p := acessobd.RegistarExportacaoParams{ExportacaoID: idT34, Tipo: "MOVIMENTOS", Formato: "CSV", Desde: t0T34,
		Ate: t0T34.Add(time.Hour), Ficheiro: idT34 + ".csv", Linhas: 3, Utilizador: "gestor", Em: t0T34}
	esperarSucesso(t, chamar(t, e, "exportacao.registar", p))
	esperarCodigo(t, chamar(t, e, "exportacao.registar", p), mensagens.CodigoDuplicado)
	d := acessobd.RegistarDescargaParams{ExportacaoID: idT34, Utilizador: "gestor", Em: t0T34}
	var r acessobd.ExportacaoRegistada
	json.Unmarshal(esperarSucesso(t, chamar(t, e, "exportacao.registar_descarga", d)).Dados, &r)
	if r.Tipo != "MOVIMENTOS" || r.Formato != "CSV" {
		t.Fatalf("descarga = %+v", r)
	}
	for _, acao := range []string{"CRIADA", "DESCARREGADA"} {
		if n := contarLinhas(t, db, `SELECT COUNT(*) FROM indicadores.auditoria_exportacao WHERE exportacao_id = ? AND acao = ? AND utilizador = 'gestor'`, idT34, acao); n != 1 {
			t.Errorf("auditoria %s = %d linhas; esperada 1", acao, n)
		}
	}
	d.ExportacaoID = "00T34000000000000000000002"
	esperarCodigo(t, chamar(t, e, "exportacao.registar_descarga", d), mensagens.CodigoNaoEncontrado)
}

func TestAnonimizarAntigos(t *testing.T) {
	e, db := prepararT34(t)
	corte := t0T34.Add(24 * time.Hour)
	for i := range 3 {
		inserirMovimento(t, db, fmt.Sprintf("T34-V%d", i), t0T34, "P-0123456789abcdef")
	}
	inserirMovimento(t, db, "T34-NOVO", corte, "P-0123456789abcdef")
	if _, err := db.Exec(`INSERT INTO alocacao.escala (servico_id, viatura_id, tipo_viatura, comprimento_m, chegada_prevista, partida_prevista, recebida_em)
		VALUES ('T34-S1', 'P-0123456789abcdef', 'URBANO', 12, ?, ?, ?)`, t0T34, t0T34.Add(time.Minute), t0T34); err != nil {
		t.Fatal(err)
	}
	var r acessobd.AnonimizarAntigosResultado
	p := acessobd.AnonimizarAntigosParams{AntesDe: corte, Limite: 2}
	json.Unmarshal(esperarSucesso(t, chamar(t, e, "exportacao.anonimizar_antigos", p)).Dados, &r)
	if r.Eventos != 2 || r.Escalas != 1 || !r.Restam {
		t.Fatalf("1.ª passagem = %+v", r)
	}
	json.Unmarshal(esperarSucesso(t, chamar(t, e, "exportacao.anonimizar_antigos", p)).Dados, &r)
	if r.Eventos != 1 || r.Escalas != 0 || r.Restam {
		t.Fatalf("2.ª passagem = %+v", r)
	}
	if n := contarLinhas(t, db, `SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id LIKE 'T34-%' AND viatura_id IS NOT NULL`); n != 1 {
		t.Fatalf("%d eventos com viatura; só o recente a devia manter", n)
	}
}
