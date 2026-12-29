//go:build integracao

package main

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Tudo o que é gravado por estes testes tem anomalia_uid e fonte_id a começar por T33-.
func prepararT33(t *testing.T) (*Executor, *sql.DB) {
	t.Helper()
	db := bdDeTeste(t)
	limpar := func() {
		if _, err := db.Exec(`DELETE FROM indicadores.anomalia_evento WHERE anomalia_uid LIKE 'T33-%' OR fonte_id LIKE 'T33-%'`); err != nil {
			t.Fatalf("limpar T33: %v", err)
		}
	}
	limpar()
	t.Cleanup(limpar)
	return executorReal(t, db), db
}

func texto(s string) *string { return &s }

var t0T33 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func anomaliaT33(uid, fonte, motivo string, minuto int) acessobd.GravarAnomaliaParams {
	return acessobd.GravarAnomaliaParams{
		AnomaliaUID: "T33-" + uid, EventoID: texto("T33-EV-" + uid), FonteID: texto("T33-" + fonte), EspacoID: texto("CAIS01"),
		Origem: "c1-aquisicao", PayloadOriginal: json.RawMessage(`{"evento_id":"x"}`),
		Motivo: motivo, DetetadoEm: t0T33.Add(time.Duration(minuto) * time.Minute),
	}
}

func listarT33(t *testing.T, e *Executor, p acessobd.ListarAnomaliasParams) []acessobd.AnomaliaRegistada {
	t.Helper()
	r := esperarSucesso(t, chamar(t, e, "indicadores.listar_anomalias", p))
	var out []acessobd.AnomaliaRegistada
	if err := json.Unmarshal(r.Dados, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func uids(l []acessobd.AnomaliaRegistada) []string {
	var out []string
	for _, a := range l {
		out = append(out, *a.AnomaliaUID)
	}
	return out
}

func TestGravarAnomaliaReentregaNaoDuplica(t *testing.T) {
	e, db := prepararT33(t)
	a := anomaliaT33("1", "FONTE-A", "SENSOR_DESCONHECIDO: fonte X não está na topologia", 0)
	esperarSucesso(t, chamar(t, e, "indicadores.gravar_anomalia", a))
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_anomalia", a), mensagens.CodigoDuplicado)
	if n := contarLinhas(t, db, `SELECT COUNT(*) FROM indicadores.anomalia_evento WHERE anomalia_uid = ?`, "T33-1"); n != 1 {
		t.Fatalf("linhas depois da reentrega = %d; esperada 1", n)
	}

	l := listarT33(t, e, acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A")})
	if len(l) != 1 || *l[0].EventoID != "T33-EV-1" || *l[0].Origem != "c1-aquisicao" || *l[0].EspacoID != "CAIS01" ||
		l[0].Motivo != a.Motivo || !l[0].DetetadoEm.Equal(a.DetetadoEm) || string(l[0].PayloadOriginal) != `{"evento_id":"x"}` {
		t.Fatalf("anomalia lida: %+v (payload %s)", l, l[0].PayloadOriginal)
	}
}

func TestGravarAnomaliaSemCamposOpcionais(t *testing.T) {
	e, _ := prepararT33(t)
	esperarSucesso(t, chamar(t, e, "indicadores.gravar_anomalia", acessobd.GravarAnomaliaParams{
		AnomaliaUID: "T33-SO", Motivo: "JSON_INVALIDO", DetetadoEm: t0T33}))
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_anomalia", acessobd.GravarAnomaliaParams{
		AnomaliaUID: "T33-SEM-DATA", Motivo: "X"}), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_anomalia", acessobd.GravarAnomaliaParams{
		Motivo: "X", DetetadoEm: t0T33}), mensagens.CodigoInvalido)
}

func TestListarAnomaliasFiltros(t *testing.T) {
	e, _ := prepararT33(t)
	for _, a := range []acessobd.GravarAnomaliaParams{
		anomaliaT33("A1", "FONTE-A", "SENSOR_DESCONHECIDO: x", 0),
		anomaliaT33("A2", "FONTE-A", "FONTE_INDISPONIVEL: sem eventos há 5m", 10),
		anomaliaT33("A3", "FONTE-A", "SENSOR_DESCONHECIDO", 20),
		anomaliaT33("B1", "FONTE-B", "SENSOR_DESCONHECIDO: y", 5),
		// SENSORXDESCONHECIDO não pode apanhar o filtro SENSOR_DESCONHECIDO (o "_" não é curinga).
		anomaliaT33("B2", "FONTE-B", "SENSORXDESCONHECIDO: z", 6),
	} {
		esperarSucesso(t, chamar(t, e, "indicadores.gravar_anomalia", a))
	}

	casos := []struct {
		nome   string
		p      acessobd.ListarAnomaliasParams
		espera []string
	}{
		{"por fonte, mais recente primeiro", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A")}, []string{"T33-A3", "T33-A2", "T33-A1"}},
		{"por motivo (com e sem detalhe)", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A"), Motivo: texto("SENSOR_DESCONHECIDO")}, []string{"T33-A3", "T33-A1"}},
		{"motivo exato, sem curinga", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-B"), Motivo: texto("SENSOR_DESCONHECIDO")}, []string{"T33-B1"}},
		{"período inclusivo", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A"), Desde: tempo(t0T33.Add(10 * time.Minute)), Ate: tempo(t0T33.Add(20 * time.Minute))}, []string{"T33-A3", "T33-A2"}},
		{"só até", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A"), Ate: tempo(t0T33.Add(9 * time.Minute))}, []string{"T33-A1"}},
		{"limite", acessobd.ListarAnomaliasParams{FonteID: texto("T33-FONTE-A"), Limite: 2}, []string{"T33-A3", "T33-A2"}},
		{"fonte sem anomalias", acessobd.ListarAnomaliasParams{FonteID: texto("T33-NADA")}, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := uids(listarT33(t, e, c.p)); fmtLista(got) != fmtLista(c.espera) {
				t.Fatalf("obtive %v; esperado %v", got, c.espera)
			}
		})
	}

	for nome, p := range map[string]acessobd.ListarAnomaliasParams{
		"limite acima de 500": {Limite: 501},
		"limite negativo":     {Limite: -1},
		"motivo desconhecido": {Motivo: texto("NAO_EXISTE")},
		"até antes de desde":  {Desde: tempo(t0T33), Ate: tempo(t0T33.Add(-time.Minute))},
	} {
		t.Run(nome, func(t *testing.T) {
			esperarCodigo(t, chamar(t, e, "indicadores.listar_anomalias", p), mensagens.CodigoInvalido)
		})
	}
}

func tempo(t time.Time) *time.Time { return &t }

func fmtLista(l []string) string {
	b, _ := json.Marshal(l)
	if l == nil {
		return "[]"
	}
	return string(b)
}

// Os indicadores destes testes têm o nome a começar por t31_.
func TestGravarIndicadoresRepetirAtualiza(t *testing.T) {
	db := bdDeTeste(t)
	limpar := func() {
		if _, err := db.Exec(`DELETE FROM indicadores.indicador_utilizacao WHERE nome LIKE 't31\_%'`); err != nil {
			t.Fatalf("limpar T31: %v", err)
		}
	}
	limpar()
	t.Cleanup(limpar)
	e := executorReal(t, db)

	fim := time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)
	ind := func(ambito string, valor float64) mensagens.Indicador {
		return mensagens.Indicador{Nome: "t31_taxa", Ambito: ambito, Valor: valor, Unidade: "%",
			PeriodoInicio: fim.Add(-time.Hour), PeriodoFim: fim, CalculadoEm: fim}
	}
	esperarSucesso(t, chamar(t, e, "indicadores.gravar_indicadores",
		acessobd.GravarIndicadoresParams{Indicadores: []mensagens.Indicador{ind("TERMINAL", 52.78), ind("ESPACO:CAIS01", 75)}}))
	// O mesmo ciclo outra vez (reinício no mesmo período): atualiza, não duplica.
	esperarSucesso(t, chamar(t, e, "indicadores.gravar_indicadores",
		acessobd.GravarIndicadoresParams{Indicadores: []mensagens.Indicador{ind("TERMINAL", 60)}}))

	if n := contarLinhas(t, db, `SELECT COUNT(*) FROM indicadores.indicador_utilizacao WHERE nome = 't31_taxa'`); n != 2 {
		t.Fatalf("%d linhas, esperava 2", n)
	}
	var valor float64
	if err := db.QueryRow(`SELECT valor FROM indicadores.indicador_utilizacao WHERE nome = 't31_taxa' AND ambito = 'TERMINAL'`).Scan(&valor); err != nil {
		t.Fatal(err)
	}
	if valor != 60 {
		t.Errorf("valor %v, esperava 60 (atualizado)", valor)
	}

	// Um lote com um indicador inválido não grava nada.
	mau := ind("TIPO:CAIS", 1)
	mau.Unidade = ""
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_indicadores",
		acessobd.GravarIndicadoresParams{Indicadores: []mensagens.Indicador{ind("ZONA:NORTE", 1), mau}}), mensagens.CodigoInvalido)
	esperarCodigo(t, chamar(t, e, "indicadores.gravar_indicadores", acessobd.GravarIndicadoresParams{}), mensagens.CodigoInvalido)
	if n := contarLinhas(t, db, `SELECT COUNT(*) FROM indicadores.indicador_utilizacao WHERE nome = 't31_taxa'`); n != 2 {
		t.Fatalf("%d linhas depois dos lotes inválidos, esperava 2", n)
	}
}
