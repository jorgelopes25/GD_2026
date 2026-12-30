package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var t0Exp = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

// bdExportacao devolve páginas preparadas e regista os pedidos.
type bdExportacao struct {
	paginas    []any // uma por pedido de consulta
	consultas  []acessobd.ConsultarExportacaoParams
	registadas []acessobd.RegistarExportacaoParams
	anonimizar []acessobd.AnonimizarAntigosResultado
	cortes     []time.Time
	falhar     map[string]error
}

func (b *bdExportacao) Executar(_ context.Context, op, _ string, params, resultado any) error {
	if err := b.falhar[op]; err != nil {
		return err
	}
	var v any
	switch p := params.(type) {
	case acessobd.ConsultarExportacaoParams:
		v = b.paginas[len(b.consultas)]
		b.consultas = append(b.consultas, p)
	case acessobd.RegistarExportacaoParams:
		b.registadas = append(b.registadas, p)
	case acessobd.AnonimizarAntigosParams:
		v = b.anonimizar[len(b.cortes)]
		b.cortes = append(b.cortes, p.AntesDe)
	default:
		return fmt.Errorf("operação inesperada: %s", op)
	}
	if resultado != nil {
		j, _ := json.Marshal(v)
		return json.Unmarshal(j, resultado)
	}
	return nil
}

func exportadorTeste(t *testing.T, bd *bdExportacao, max int) *Exportador {
	t.Helper()
	return NovoExportador(bd, relogio.NovoFalso(t0Exp), logMudo(), metricas.Novo(), t.TempDir(), max, time.Minute)
}

func pedirExportacao(e *Exportador, tipo, formato string) mensagens.RespostaGestor {
	p, _ := json.Marshal(pedidoExportacao{Tipo: tipo, Formato: formato, Desde: t0Exp.Add(-time.Hour), Ate: t0Exp})
	return e.criar(context.Background(), mensagens.ComandoGestor{Comando: "exportacao.criar", Utilizador: "gestor", Parametros: p})
}

func movimento(id string, viatura *string) acessobd.LinhaMovimento {
	ocupado := "OCUPADO"
	return acessobd.LinhaMovimento{EventoID: id, FonteID: "SENSOR-CAIS01", EspacoID: "CAIS01", ViaturaPseudonimo: viatura,
		TipoEvento: "OCUPACAO", Estado: &ocupado, TsEvento: t0Exp.Add(-time.Minute)}
}

func duasPaginas() *bdExportacao {
	return &bdExportacao{paginas: []any{
		acessobd.PaginaExportacao[acessobd.LinhaMovimento]{
			Linhas:  []acessobd.LinhaMovimento{movimento("E1", refTexto("P-0123456789abcdef")), movimento("E2", refTexto("V-0042"))},
			Proximo: &acessobd.Cursor{Em: t0Exp, ID: "E2"}},
		acessobd.PaginaExportacao[acessobd.LinhaMovimento]{Linhas: []acessobd.LinhaMovimento{movimento("E3", nil)}},
	}}
}

func lerUnico(t *testing.T, dir string) (nome, conteudo string) {
	t.Helper()
	fs, _ := os.ReadDir(dir)
	if len(fs) != 1 {
		t.Fatalf("%d ficheiros; esperado 1", len(fs))
	}
	b, err := os.ReadFile(filepath.Join(dir, fs[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	return fs[0].Name(), string(b)
}

func TestExportarCSV(t *testing.T) {
	bd := duasPaginas()
	e := exportadorTeste(t, bd, 100)
	r := pedirExportacao(e, "MOVIMENTOS", "CSV")
	if !r.Sucesso {
		t.Fatalf("exportação falhou: %s", r.Erro)
	}
	var d struct {
		ID     string `json:"exportacao_id"`
		Linhas int    `json:"linhas"`
	}
	json.Unmarshal(r.Dados, &d)
	nome, texto := lerUnico(t, e.dir)
	if nome != d.ID+".csv" || !mensagens.IDValido(d.ID) || d.Linhas != 3 {
		t.Fatalf("ficheiro %s, resposta %+v", nome, d)
	}
	linhas, err := csv.NewReader(strings.NewReader(texto)).ReadAll()
	if err != nil || len(linhas) != 4 {
		t.Fatalf("CSV com %d linhas (%v); esperadas 4 com o cabeçalho", len(linhas), err)
	}
	if got := strings.Join(linhas[0], ","); got != "evento_id,fonte_id,espaco_id,viatura_pseudonimo,tipo_evento,estado,ts_evento" {
		t.Fatalf("cabeçalho = %s", got)
	}
	if linhas[1][3] != "P-0123456789abcdef" || linhas[2][3] != "" || strings.Contains(texto, "V-0042") {
		t.Fatalf("um identificador em claro não pode sair: %s", texto)
	}
	if len(bd.consultas) != 2 || bd.consultas[0].Depois != nil || bd.consultas[1].Depois == nil || bd.consultas[1].Depois.ID != "E2" {
		t.Fatalf("paginação errada: %+v", bd.consultas)
	}
	if len(bd.registadas) != 1 || bd.registadas[0].Utilizador != "gestor" || bd.registadas[0].Linhas != 3 || bd.registadas[0].Ficheiro != nome {
		t.Fatalf("registo = %+v", bd.registadas)
	}
}

func TestExportarJSON(t *testing.T) {
	e := exportadorTeste(t, duasPaginas(), 100)
	if r := pedirExportacao(e, "MOVIMENTOS", "JSON"); !r.Sucesso {
		t.Fatal(r.Erro)
	}
	_, texto := lerUnico(t, e.dir)
	var l []map[string]any
	if err := json.Unmarshal([]byte(texto), &l); err != nil || len(l) != 3 || strings.Contains(texto, "V-0042") {
		t.Fatalf("JSON = %s (%v)", texto, err)
	}

	vazia := exportadorTeste(t, &bdExportacao{paginas: []any{acessobd.PaginaExportacao[acessobd.LinhaMovimento]{}}}, 100)
	if r := pedirExportacao(vazia, "MOVIMENTOS", "JSON"); !r.Sucesso {
		t.Fatal(r.Erro)
	}
	if _, texto := lerUnico(t, vazia.dir); json.Unmarshal([]byte(texto), &l) != nil || len(l) != 0 {
		t.Fatalf("exportação vazia = %q; esperada uma lista vazia", texto)
	}
}

func TestExportarNeutralizaFormulas(t *testing.T) {
	bd := &bdExportacao{paginas: []any{acessobd.PaginaExportacao[acessobd.LinhaAnomalia]{Linhas: []acessobd.LinhaAnomalia{
		{EventoID: refTexto(`=HYPERLINK("http://x")`), Motivo: "CAMPO_EM_FALTA", DetetadoEm: t0Exp}}}}}
	e := exportadorTeste(t, bd, 100)
	if r := pedirExportacao(e, "ANOMALIAS", "CSV"); !r.Sucesso {
		t.Fatal(r.Erro)
	}
	_, texto := lerUnico(t, e.dir)
	l, _ := csv.NewReader(strings.NewReader(texto)).ReadAll()
	if !strings.HasPrefix(l[1][0], "'=") {
		t.Fatalf("célula = %s", l[1][0])
	}
}

// Uma falha a meio, no registo ou por excesso de linhas não deixa nenhum ficheiro.
func TestExportacaoFalhadaNaoDeixaFicheiro(t *testing.T) {
	semRegisto := duasPaginas()
	semRegisto.falhar = map[string]error{"exportacao.registar": acessobd.ErrTimeout}
	semConsulta := duasPaginas()
	semConsulta.falhar = map[string]error{"exportacao.consultar_movimentos": acessobd.ErrTimeout}
	for nome, c := range map[string]struct {
		bd     *bdExportacao
		max    int
		codigo mensagens.CodigoResposta
	}{
		"registo":  {semRegisto, 100, mensagens.CodigoErroInterno},
		"consulta": {semConsulta, 100, mensagens.CodigoErroInterno},
		"excesso":  {duasPaginas(), 2, mensagens.CodigoInvalido},
	} {
		e := exportadorTeste(t, c.bd, c.max)
		r := pedirExportacao(e, "MOVIMENTOS", "CSV")
		if r.Sucesso || r.Codigo != c.codigo {
			t.Errorf("%s: resposta %+v", nome, r)
		}
		if fs, _ := os.ReadDir(e.dir); len(fs) != 0 {
			t.Errorf("%s: ficou %s", nome, fs[0].Name())
		}
	}
}

func TestPedidoDeExportacaoInvalido(t *testing.T) {
	bom := pedidoExportacao{Tipo: "MOVIMENTOS", Formato: "CSV", Desde: t0Exp.Add(-31 * 24 * time.Hour), Ate: t0Exp}
	if msg := bom.validar(); msg != "" {
		t.Fatalf("31 dias deviam ser aceites: %s", msg)
	}
	for nome, mudar := range map[string]func(*pedidoExportacao){
		"tipo":        func(p *pedidoExportacao) { p.Tipo = "OUTRO" },
		"formato":     func(p *pedidoExportacao) { p.Formato = "XML" },
		"sem desde":   func(p *pedidoExportacao) { p.Desde = time.Time{} },
		"invertido":   func(p *pedidoExportacao) { p.Desde, p.Ate = p.Ate, p.Desde },
		"mais de 31d": func(p *pedidoExportacao) { p.Desde = p.Desde.Add(-time.Second) },
	} {
		p := bom
		mudar(&p)
		if p.validar() == "" {
			t.Errorf("%s: devia ser recusado", nome)
		}
	}
}

func TestConservacao(t *testing.T) {
	dir := t.TempDir()
	velho, novo := mensagens.NovoID(t0Exp), mensagens.NovoID(t0Exp)
	for nome, idade := range map[string]int{velho + ".csv": 31, novo + ".json": 29, "outro.csv": 90, ".exportacao-1": 31} {
		c := filepath.Join(dir, nome)
		os.WriteFile(c, []byte("x"), 0o600)
		quando := t0Exp.Add(-time.Duration(idade) * 24 * time.Hour)
		os.Chtimes(c, quando, quando)
	}
	bd := &bdExportacao{anonimizar: []acessobd.AnonimizarAntigosResultado{{Eventos: 5000, Restam: true}, {Eventos: 3, Escalas: 1}}}
	c := &Conservacao{bd: bd, rel: relogio.NovoFalso(t0Exp), log: logMudo(), dir: dir, dias: 30, periodo: 24 * time.Hour}
	if err := c.aplicar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(bd.cortes) != 2 || !bd.cortes[0].Equal(t0Exp.Add(-30*24*time.Hour)) {
		t.Fatalf("pedidos ao C9 = %v; esperados 2, com o corte há 30 dias", bd.cortes)
	}
	var ficam []string
	fs, _ := os.ReadDir(dir)
	for _, f := range fs {
		ficam = append(ficam, f.Name())
	}
	if len(ficam) != 2 || !strings.Contains(strings.Join(ficam, " "), novo) || !strings.Contains(strings.Join(ficam, " "), "outro.csv") {
		t.Fatalf("ficaram %v; esperados o recente e o que não é uma exportação", ficam)
	}
}

func refTexto(s string) *string { return &s }
