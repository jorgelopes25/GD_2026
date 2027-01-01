package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
)

// c9Falso imita indicadores.gravar_anomalia (anomalia_uid único → DUPLICADO) e regista os pedidos.
type c9Falso struct {
	mu      sync.Mutex
	linhas  map[string]acessobd.GravarAnomaliaParams
	chaves  []string
	listado *acessobd.ListarAnomaliasParams
	falhar  error
	lotes   [][]mensagens.Indicador // indicadores.gravar_indicadores
	regras  map[string][]acessobd.RegraAlerta
	alertas map[string]mensagens.Alerta
	ops     []string
}

func novoC9Falso() *c9Falso { return &c9Falso{linhas: map[string]acessobd.GravarAnomaliaParams{}} }

func (c *c9Falso) Executar(_ context.Context, operacao, chave string, params, resultado any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if chave == "" {
		return fmt.Errorf("%w: %s sem chave de ordenação", acessobd.ErrInvalido, operacao)
	}
	if c.falhar != nil {
		err := c.falhar
		c.falhar = nil
		return err
	}
	b, _ := json.Marshal(params)
	c.ops = append(c.ops, operacao)
	if c.regras == nil {
		c.regras, c.alertas = map[string][]acessobd.RegraAlerta{}, map[string]mensagens.Alerta{}
	}
	devolver := func(v any) {
		if resultado != nil {
			saida, _ := json.Marshal(v)
			json.Unmarshal(saida, resultado)
		}
	}
	switch operacao {
	case "indicadores.listar_regras":
		var out []acessobd.RegraAlerta
		for _, vs := range c.regras {
			out = append(out, vs[len(vs)-1])
		}
		devolver(out)
	case "indicadores.gravar_regra":
		var p acessobd.GravarRegraParams
		json.Unmarshal(b, &p)
		if len(c.regras[p.Regra.RegraID]) != p.VersaoEsperada {
			return acessobd.ErrConflito
		}
		r := p.Regra
		r.Versao, r.CriadaPor, r.CriadaEm = p.VersaoEsperada+1, p.Utilizador, p.Agora
		c.regras[r.RegraID] = append(c.regras[r.RegraID], r)
		devolver(r)
	case "indicadores.gravar_alerta":
		var a mensagens.Alerta
		json.Unmarshal(b, &a)
		if a.Validar() != nil {
			return acessobd.ErrInvalido
		}
		if _, existe := c.alertas[a.AlertaID]; existe {
			return acessobd.ErrDuplicado
		}
		c.alertas[a.AlertaID] = a
	case "indicadores.atualizar_alerta":
		var p acessobd.AtualizarAlertaParams
		json.Unmarshal(b, &p)
		a, existe := c.alertas[p.AlertaID]
		if !existe {
			return acessobd.ErrNaoEncontrado
		}
		if a.Estado != p.DeEstado {
			return acessobd.ErrConflito
		}
		a.Estado, a.AlteradoEm = p.Estado, p.Em
		c.alertas[p.AlertaID] = a
		devolver(a)
	case "indicadores.listar_alertas_abertos":
		var out []mensagens.Alerta
		for _, a := range c.alertas {
			if a.Estado != mensagens.AlertaResolvido {
				out = append(out, a)
			}
		}
		devolver(out)
	case "indicadores.gravar_anomalia":
		var p acessobd.GravarAnomaliaParams
		json.Unmarshal(b, &p)
		if p.AnomaliaUID == "" || p.Motivo == "" || utf8.RuneCountInString(p.Motivo) > 255 {
			return acessobd.ErrInvalido
		}
		if _, existe := c.linhas[p.AnomaliaUID]; existe {
			return acessobd.ErrDuplicado
		}
		c.linhas[p.AnomaliaUID] = p
		c.chaves = append(c.chaves, chave)
	case "indicadores.listar_anomalias":
		var p acessobd.ListarAnomaliasParams
		json.Unmarshal(b, &p)
		c.listado = &p
		saida, _ := json.Marshal([]acessobd.AnomaliaRegistada{{Motivo: "SENSOR_DESCONHECIDO: x", DetetadoEm: t0}})
		json.Unmarshal(saida, resultado)
	case "indicadores.gravar_indicadores":
		var p acessobd.GravarIndicadoresParams
		json.Unmarshal(b, &p)
		if len(p.Indicadores) == 0 {
			return acessobd.ErrInvalido
		}
		c.lotes = append(c.lotes, p.Indicadores)
		c.chaves = append(c.chaves, chave)
	default:
		return errors.New("operação inesperada: " + operacao)
	}
	return nil
}

var t0 = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func logMudo() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func mensagemAnomalia(t *testing.T, a mensagens.Anomalia) kafka.Mensagem {
	t.Helper()
	env, err := mensagens.NovoEnvelope(mensagens.TipoAnomalia, a.Origem, "teste", a, t0)
	if err != nil {
		t.Fatal(err)
	}
	return kafka.Mensagem{Topico: mensagens.TopicoAnomalias, Envelope: env}
}

func p(s string) *string { return &s }

func anomaliaSensorDesconhecido(id string) mensagens.Anomalia {
	return mensagens.Anomalia{
		AnomaliaID: id, Motivo: mensagens.MotivoSensorDesconhecido, Detalhe: "fonte SENSOR-X não está na topologia",
		Origem: "c1-aquisicao", EventoID: p("E1"), FonteID: p("SENSOR-X"), EspacoID: p("CAIS99"),
		PayloadOriginal: json.RawMessage(`{"evento_id":"E1"}`), DetetadoEm: t0,
	}
}

func TestRegistoGravaACadaAnomaliaComOsCamposDaMensagem(t *testing.T) {
	c9 := novoC9Falso()
	r := NovoRegistoAnomalias(c9, logMudo(), metricas.Novo())
	if err := r.Tratar(context.Background(), mensagemAnomalia(t, anomaliaSensorDesconhecido("A1"))); err != nil {
		t.Fatal(err)
	}
	g, ok := c9.linhas["A1"]
	if !ok {
		t.Fatal("anomalia não gravada")
	}
	if *g.EventoID != "E1" || *g.FonteID != "SENSOR-X" || *g.EspacoID != "CAIS99" || g.Origem != "c1-aquisicao" ||
		!g.DetetadoEm.Equal(t0) || string(g.PayloadOriginal) != `{"evento_id":"E1"}` ||
		g.Motivo != "SENSOR_DESCONHECIDO: fonte SENSOR-X não está na topologia" {
		t.Fatalf("linha gravada: %+v", g)
	}
	if c9.chaves[0] != "SENSOR-X" {
		t.Fatalf("chave de ordenação %q; esperada a fonte", c9.chaves[0])
	}
}

// Reentrega da mesma anomalia não cria duas linhas e não volta ao consumidor como erro.
func TestRegistoReentregaNaoDuplica(t *testing.T) {
	c9 := novoC9Falso()
	reg := metricas.Novo()
	r := NovoRegistoAnomalias(c9, logMudo(), reg)
	m := mensagemAnomalia(t, anomaliaSensorDesconhecido("A1"))
	for i := 0; i < 3; i++ {
		if err := r.Tratar(context.Background(), m); err != nil {
			t.Fatalf("entrega %d: %v", i+1, err)
		}
	}
	if len(c9.linhas) != 1 {
		t.Fatalf("linhas = %d; esperada 1", len(c9.linhas))
	}
	inst := reg.Instantaneo()
	if fmt.Sprint(inst["anomalias_gravadas"]) != "1" || fmt.Sprint(inst["anomalias_repetidas"]) != "2" {
		t.Fatalf("métricas: %v", inst)
	}
}

func TestRegistoAnomaliaSemFonteUsaOIdentificadorComoChave(t *testing.T) {
	c9 := novoC9Falso()
	r := NovoRegistoAnomalias(c9, logMudo(), metricas.Novo())
	a := mensagens.Anomalia{AnomaliaID: "A2", Motivo: mensagens.MotivoJSONInvalido, Origem: "c1-aquisicao", DetetadoEm: t0}
	if err := r.Tratar(context.Background(), mensagemAnomalia(t, a)); err != nil {
		t.Fatal(err)
	}
	if c9.chaves[0] != "A2" || c9.linhas["A2"].Motivo != "JSON_INVALIDO" {
		t.Fatalf("chave %q, motivo %q", c9.chaves[0], c9.linhas["A2"].Motivo)
	}
}

func TestRegistoMensagemIlegivelESaltada(t *testing.T) {
	r := NovoRegistoAnomalias(novoC9Falso(), logMudo(), metricas.Novo())
	m := kafka.Mensagem{Envelope: mensagens.Envelope{Tipo: "outra_coisa", Payload: []byte(`{}`)}}
	if err := r.Tratar(context.Background(), m); !errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("esperado ErrDescartar, obtive %v", err)
	}
}

func TestRegistoFalhaDoC9VoltaAoConsumidor(t *testing.T) {
	c9 := novoC9Falso()
	c9.falhar = acessobd.ErrTimeout
	r := NovoRegistoAnomalias(c9, logMudo(), metricas.Novo())
	m := mensagemAnomalia(t, anomaliaSensorDesconhecido("A1"))
	err := r.Tratar(context.Background(), m)
	if err == nil || errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("uma falha passageira do C9 tem de ser repetida pelo consumidor: %v", err)
	}
	if err := r.Tratar(context.Background(), m); err != nil || len(c9.linhas) != 1 {
		t.Fatalf("a repetição devia gravar: %v", err)
	}
}

func TestRegistoRecusaDoC9ESaltada(t *testing.T) {
	c9 := novoC9Falso()
	c9.falhar = fmt.Errorf("%w: campo", acessobd.ErrInvalido)
	r := NovoRegistoAnomalias(c9, logMudo(), metricas.Novo())
	if err := r.Tratar(context.Background(), mensagemAnomalia(t, anomaliaSensorDesconhecido("A1"))); !errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("esperado ErrDescartar, obtive %v", err)
	}
}

func TestTextoMotivo(t *testing.T) {
	if got := textoMotivo(mensagens.MotivoDuplicado, ""); got != "DUPLICADO" {
		t.Errorf("sem detalhe: %q", got)
	}
	if got := textoMotivo(mensagens.MotivoDuplicado, "  repetido  "); got != "DUPLICADO: repetido" {
		t.Errorf("com detalhe: %q", got)
	}
	longo := textoMotivo(mensagens.MotivoValorInvalido, strings.Repeat("ç", 400))
	if n := utf8.RuneCountInString(longo); n != 255 || !utf8.ValidString(longo) || !strings.HasPrefix(longo, "VALOR_INVALIDO: ç") {
		t.Errorf("cortado: %d caracteres, UTF-8 válido %v", n, utf8.ValidString(longo))
	}
}

func comando(t *testing.T, params any) mensagens.ComandoGestor {
	t.Helper()
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return mensagens.ComandoGestor{Comando: "indicadores.listar_anomalias", Utilizador: "gestor", Parametros: b}
}

func TestListarAnomaliasPassaOsFiltrosAoC9(t *testing.T) {
	c9 := novoC9Falso()
	c := &Comandos{bd: c9, log: logMudo()}
	desde, ate := t0, t0.Add(time.Hour)
	resp := c.listarAnomalias(context.Background(), comando(t, map[string]any{
		"fonte_id": "SENSOR-X", "motivo": "SENSOR_DESCONHECIDO", "desde": desde, "ate": ate, "limite": 20}))
	if !resp.Sucesso {
		t.Fatalf("resposta: %+v", resp)
	}
	l := c9.listado
	if *l.FonteID != "SENSOR-X" || *l.Motivo != "SENSOR_DESCONHECIDO" || !l.Desde.Equal(desde) || !l.Ate.Equal(ate) || l.Limite != 20 {
		t.Fatalf("filtros enviados ao C9: %+v", l)
	}
	var lista []acessobd.AnomaliaRegistada
	if err := json.Unmarshal(resp.Dados, &lista); err != nil || len(lista) != 1 {
		t.Fatalf("dados: %s (%v)", resp.Dados, err)
	}
}

func TestListarAnomaliasSemFiltrosUsaOLimitePorOmissao(t *testing.T) {
	c9 := novoC9Falso()
	c := &Comandos{bd: c9, log: logMudo()}
	for _, cmd := range []mensagens.ComandoGestor{
		{Comando: "indicadores.listar_anomalias", Utilizador: "gestor"},
		comando(t, map[string]any{"fonte_id": ""}),
	} {
		if resp := c.listarAnomalias(context.Background(), cmd); !resp.Sucesso {
			t.Fatalf("resposta: %+v", resp)
		}
		if c9.listado.Limite != 100 || c9.listado.FonteID != nil {
			t.Fatalf("filtros: %+v", c9.listado)
		}
	}
}

func TestListarAnomaliasRecusaFiltrosInvalidos(t *testing.T) {
	c := &Comandos{bd: novoC9Falso(), log: logMudo()}
	for nome, params := range map[string]any{
		"limite acima de 500": map[string]any{"limite": 501},
		"limite negativo":     map[string]any{"limite": -3},
		"motivo desconhecido": map[string]any{"motivo": "INVENTADO"},
		"até antes de desde":  map[string]any{"desde": t0, "ate": t0.Add(-time.Second)},
		"data mal escrita":    map[string]any{"desde": "ontem"},
		"limite em texto":     map[string]any{"limite": "10"},
	} {
		if resp := c.listarAnomalias(context.Background(), comando(t, params)); resp.Sucesso || resp.Codigo != mensagens.CodigoInvalido {
			t.Errorf("%s: %+v", nome, resp)
		}
	}
}

func TestListarAnomaliasFalhaDoC9(t *testing.T) {
	c9 := novoC9Falso()
	c9.falhar = acessobd.ErrTimeout
	c := &Comandos{bd: c9, log: logMudo()}
	if resp := c.listarAnomalias(context.Background(), comando(t, map[string]any{})); resp.Sucesso || resp.Codigo != mensagens.CodigoErroInterno {
		t.Fatalf("resposta: %+v", resp)
	}
}
