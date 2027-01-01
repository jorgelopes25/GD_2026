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

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var t0Proj = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

var posicaoTeste int64

// msg constrói a mensagem que o consumidor entregaria.
func msg(t *testing.T, topico, chave, tipo string, payload any) kafka.Mensagem {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "teste", "teste", payload, t0Proj)
	if err != nil {
		t.Fatal(err)
	}
	posicaoTeste++
	return kafka.Mensagem{Topico: topico, Particao: 0, Posicao: posicaoTeste, Chave: chave, Envelope: env}
}

func espacoMsg(t *testing.T, id string, estado mensagens.EstadoEspaco) kafka.Mensagem {
	return msg(t, mensagens.TopicoEstado, id, mensagens.TipoEstadoEspaco, mensagens.EstadoEspacoMsg{
		EspacoID: id, Estado: estado, SyncStatus: mensagens.SincSincronizado, AlteradoEm: t0Proj})
}

func atribuicaoMsg(t *testing.T, id string, estado mensagens.EstadoAtribuicao) kafka.Mensagem {
	a := &mensagens.Atribuicao{AtribuicaoID: id, ServicoID: "S010", EspacoID: "CAIS03", Estado: estado,
		InicioPrevisto: t0Proj, FimPrevisto: t0Proj.Add(10 * time.Minute)}
	return msg(t, mensagens.TopicoAlocacoes, "CAIS03", mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{
		Tipo: mensagens.EventoAlocAtribuicao, Atribuicao: a, EspacoID: "CAIS03", ServicoID: "S010", OcorridoEm: t0Proj})
}

func alertaMsg(t *testing.T, id string, estado mensagens.EstadoAlerta) kafka.Mensagem {
	return msg(t, mensagens.TopicoAlertas, id, mensagens.TipoAlerta, mensagens.Alerta{AlertaID: id, RegraID: "R1",
		RegraVersao: 1, Severidade: "AVISO", Titulo: "x", Estado: estado, EmitidoEm: t0Proj, AlteradoEm: t0Proj})
}

func campo(t *testing.T, dados json.RawMessage, nome string) any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(dados, &m); err != nil {
		t.Fatalf("dados ilegíveis %s: %v", dados, err)
	}
	return m[nome]
}

// Cada tópico alimenta o seu tipo, com a chave da tabela da T24.
func TestProjecoesAplicarCadaTipo(t *testing.T) {
	cfgDados, _ := json.Marshal(map[string]any{"espaco_id": "CAIS01"})
	casos := []struct {
		nome         string
		m            kafka.Mensagem
		tipo, chave  string
		campo, valor string
	}{
		{"espaço", espacoMsg(t, "CAIS01", mensagens.EspacoOcupado), projEspaco, "CAIS01", "estado", "OCUPADO"},
		{"parque", msg(t, mensagens.TopicoEstado, "PARQUE:CCTB", mensagens.TipoEstadoParque,
			mensagens.EstadoParqueMsg{ParqueID: "CCTB", Ocupados: 4, Capacidade: 60, AlteradoEm: t0Proj}), projParque, "CCTB", "parque_id", "CCTB"},
		{"configuração", msg(t, mensagens.TopicoConfiguracao, "ESPACO:CAIS01", mensagens.TipoElementoConfiguracao,
			mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "CAIS01", Versao: 1, Dados: cfgDados}), projConfiguracao, "ESPACO:CAIS01", "id", "CAIS01"},
		{"atribuição", atribuicaoMsg(t, "A1", mensagens.AtribuicaoAtiva), projAtribuicao, "A1", "servico_id", "S010"},
		{"alerta", alertaMsg(t, "AL1", mensagens.AlertaAtivo), projAlerta, "AL1", "estado", "ATIVO"},
		{"previsão", msg(t, mensagens.TopicoPrevisoes, "TIPO:CAIS", mensagens.TipoPrevisao, mensagens.Previsao{
			PrevisaoID: "P1", TipoEspaco: mensagens.EspacoCais, CalculadaEm: t0Proj}), projPrevisao, "CAIS", "previsao_id", "P1"},
		{"indicador", msg(t, mensagens.TopicoIndicadores, "taxa|TERMINAL", mensagens.TipoIndicador, mensagens.Indicador{
			Nome: "taxa", Ambito: "TERMINAL", PeriodoInicio: t0Proj, PeriodoFim: t0Proj, CalculadoEm: t0Proj}),
			projIndicador, mensagens.ChaveIndicador("taxa", "TERMINAL"), "nome", "taxa"},
		{"simulação", msg(t, mensagens.TopicoSimulacaoResultados, "C1", mensagens.TipoResultadoSimulacao, mensagens.ResultadoSimulacao{
			CenarioID: "C1", ResultadoID: "R1", ConcluidoEm: t0Proj}), projSimulacao, "C1", "resultado_id", "R1"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			p := NovasProjecoes()
			a, mudou, err := p.Aplicar(c.m)
			if err != nil || !mudou || a.Tipo != c.tipo || a.Chave != c.chave {
				t.Fatalf("aplicar: %+v mudou=%v err=%v; esperado %s/%s", a, mudou, err, c.tipo, c.chave)
			}
			d, ok := p.Obter(c.tipo, c.chave)
			if !ok || campo(t, d, c.campo) != c.valor {
				t.Fatalf("obter %s/%s: %s", c.tipo, c.chave, d)
			}
			if l := p.Listar(c.tipo); len(l) != 1 {
				t.Fatalf("listar: %d itens", len(l))
			}
		})
	}
}

func TestProjecoesSubstituiEIgualNaoMuda(t *testing.T) {
	p := NovasProjecoes()
	m := espacoMsg(t, "CAIS01", mensagens.EspacoOcupado)
	p.Aplicar(m)
	if _, mudou, _ := p.Aplicar(m); mudou {
		t.Fatal("a mesma mensagem outra vez não muda nada")
	}
	if _, mudou, _ := p.Aplicar(espacoMsg(t, "CAIS01", mensagens.EspacoLivre)); !mudou {
		t.Fatal("estado novo devia mudar")
	}
	d, _ := p.Obter(projEspaco, "CAIS01")
	if campo(t, d, "estado") != "LIVRE" || p.Quantos(projEspaco) != 1 {
		t.Fatalf("substitui: %s", d)
	}
}

func TestProjecoesConfiguracaoRemovidaApaga(t *testing.T) {
	p := NovasProjecoes()
	dados, _ := json.Marshal(map[string]any{"espaco_id": "CAIS09"})
	p.Aplicar(msg(t, mensagens.TopicoConfiguracao, "ESPACO:CAIS09", mensagens.TipoElementoConfiguracao,
		mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "CAIS09", Versao: 1, Dados: dados}))
	a, mudou, err := p.Aplicar(msg(t, mensagens.TopicoConfiguracao, "ESPACO:CAIS09", mensagens.TipoElementoConfiguracao,
		mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "CAIS09", Versao: 2, Removido: true}))
	if err != nil || !mudou || !a.Remover || a.Dados != nil {
		t.Fatalf("remoção: %+v %v %v", a, mudou, err)
	}
	if _, ok := p.Obter(projConfiguracao, "ESPACO:CAIS09"); ok {
		t.Fatal("o elemento removido continua na projeção")
	}
	if _, mudou, _ := p.Aplicar(msg(t, mensagens.TopicoConfiguracao, "ESPACO:CAIS09", mensagens.TipoElementoConfiguracao,
		mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoEspaco, ID: "CAIS09", Versao: 3, Removido: true})); mudou {
		t.Fatal("remover o que já não existe não muda nada")
	}
}

func TestProjecoesMensagensSemProjecao(t *testing.T) {
	p := NovasProjecoes()
	semAtribuicao := msg(t, mensagens.TopicoAlocacoes, "CAIS03", mensagens.TipoEventoAlocacaoMsg, mensagens.EventoAlocacao{
		Tipo: mensagens.EventoAlocSemEspaco, ServicoID: "S1", OcorridoEm: t0Proj})
	if _, _, err := p.Aplicar(semAtribuicao); !errors.Is(err, errIgnorada) {
		t.Fatalf("evento de alocação sem atribuição: %v", err)
	}
	if _, _, err := p.Aplicar(msg(t, mensagens.TopicoAnomalias, "x", mensagens.TipoAnomalia, map[string]any{})); !errors.Is(err, errIgnorada) {
		t.Fatalf("tópico que não é de resultado: %v", err)
	}
	estragada := espacoMsg(t, "CAIS01", mensagens.EspacoLivre)
	estragada.Envelope.Payload = []byte(`{"espaco_id": 5}`)
	if _, _, err := p.Aplicar(estragada); err == nil || errors.Is(err, errIgnorada) {
		t.Fatalf("payload ilegível devia ser erro: %v", err)
	}
	if _, _, err := p.Aplicar(espacoMsg(t, "", mensagens.EspacoLivre)); err == nil {
		t.Fatal("sem chave devia ser erro")
	}
	if p.Quantos(projEspaco) != 0 {
		t.Fatal("nada devia ter entrado")
	}
}

func TestProjecoesListarOrdenadoPorChave(t *testing.T) {
	p := NovasProjecoes()
	for _, id := range []string{"CAIS03", "CAIS01", "LUG001", "CAIS02"} {
		p.Aplicar(espacoMsg(t, id, mensagens.EspacoLivre))
	}
	var ids []string
	for _, d := range p.Listar(projEspaco) {
		ids = append(ids, campo(t, d, "espaco_id").(string))
	}
	if strings.Join(ids, ",") != "CAIS01,CAIS02,CAIS03,LUG001" {
		t.Fatalf("ordem: %v", ids)
	}
	if l := p.Listar("NAO_EXISTE"); l == nil || len(l) != 0 {
		t.Fatalf("tipo desconhecido: %v", l)
	}
}

func TestProjecoesExpirarTerminadasHaMaisDe24h(t *testing.T) {
	p := NovasProjecoes()
	p.Aplicar(atribuicaoMsg(t, "TERMINADA", mensagens.AtribuicaoTerminada))
	p.Aplicar(atribuicaoMsg(t, "REALOCADA", mensagens.AtribuicaoRealocada))
	p.Aplicar(atribuicaoMsg(t, "ATIVA", mensagens.AtribuicaoAtiva))
	p.Aplicar(alertaMsg(t, "RESOLVIDO", mensagens.AlertaResolvido))
	p.Aplicar(alertaMsg(t, "ATIVO", mensagens.AlertaAtivo))

	if fora := p.Expirar(t0Proj.Add(-time.Minute)); len(fora) != 0 {
		t.Fatalf("antes das 24 h não sai nada: %+v", fora)
	}
	fora := p.Expirar(t0Proj.Add(time.Minute))
	var chaves []string
	for _, a := range fora {
		chaves = append(chaves, a.Tipo+"/"+a.Chave)
		if !a.Remover {
			t.Fatalf("expirar devolve remoções: %+v", a)
		}
	}
	if strings.Join(chaves, ",") != "ALERTA/RESOLVIDO,ATRIBUICAO/REALOCADA,ATRIBUICAO/TERMINADA" {
		t.Fatalf("expiradas: %v", chaves)
	}
	if p.Quantos(projAtribuicao) != 1 || p.Quantos(projAlerta) != 1 {
		t.Fatal("as ativas deviam ficar")
	}
}

// c9Projecoes imita leitura.aplicar_projecoes e leitura.carregar.
type c9Projecoes struct {
	mu       sync.Mutex
	linhas   map[string]acessobd.Projecao
	posicoes map[string]acessobd.PosicaoTopico
	lotes    []acessobd.AplicarProjecoesParams
	falhar   bool
	antes    func() // corre durante a gravação (para simular alterações a meio)
}

func novoC9Projecoes() *c9Projecoes {
	return &c9Projecoes{linhas: map[string]acessobd.Projecao{}, posicoes: map[string]acessobd.PosicaoTopico{}}
}

func (c *c9Projecoes) Executar(_ context.Context, operacao, chave string, params, resultado any) error {
	if c.antes != nil {
		c.antes()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if chave == "" {
		return acessobd.ErrInvalido
	}
	if c.falhar {
		return acessobd.ErrTimeout
	}
	switch operacao {
	case "leitura.aplicar_projecoes":
		p := params.(acessobd.AplicarProjecoesParams)
		c.lotes = append(c.lotes, p)
		for _, pr := range p.Projecoes {
			if pr.Remover {
				delete(c.linhas, pr.Tipo+"|"+pr.Chave)
			} else {
				c.linhas[pr.Tipo+"|"+pr.Chave] = pr
			}
		}
		for _, pos := range p.Posicoes {
			c.posicoes[fmt.Sprintf("%s|%d", pos.Topico, pos.Particao)] = pos
		}
	case "leitura.carregar":
		r := acessobd.CarregarResultado{}
		for _, l := range c.linhas {
			r.Projecoes = append(r.Projecoes, l)
		}
		for _, pos := range c.posicoes {
			r.Posicoes = append(r.Posicoes, pos)
		}
		b, _ := json.Marshal(r)
		json.Unmarshal(b, resultado)
	default:
		return fmt.Errorf("operação inesperada %s", operacao)
	}
	return nil
}

func modeloTeste(c9 *c9Projecoes) *ModeloLeitura {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := metricas.Novo()
	rel := relogio.NovoFalso(t0Proj)
	return &ModeloLeitura{proj: NovasProjecoes(), pers: NovaPersistencia(c9, rel, log, reg), difusor: NovoDifusor(),
		rel: rel, log: log, ignoradas: reg.Contador("x")}
}

func TestPersistenciaLoteLevaAsProjecoesEAsPosicoesCertas(t *testing.T) {
	c9 := novoC9Projecoes()
	ml := modeloTeste(c9)
	m1 := espacoMsg(t, "CAIS01", mensagens.EspacoOcupado)
	m2 := espacoMsg(t, "CAIS01", mensagens.EspacoLivre) // a mesma chave: só vai a última
	m3 := espacoMsg(t, "CAIS02", mensagens.EspacoOcupado)
	m4 := espacoMsg(t, "CAIS02", mensagens.EspacoOcupado) // igual: não muda, mas a posição avança
	for _, m := range []kafka.Mensagem{m1, m2, m3, m4} {
		ml.Tratar(context.Background(), m)
	}
	ml.Tratar(context.Background(), msg(t, mensagens.TopicoAlertas, "x", mensagens.TipoAlerta, map[string]any{"alerta_id": 7})) // ilegível

	if err := ml.pers.Despejar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c9.lotes) != 1 || len(c9.lotes[0].Projecoes) != 2 {
		t.Fatalf("lote: %+v", c9.lotes)
	}
	if campo(t, c9.linhas["ESPACO|CAIS01"].Dados, "estado") != "LIVRE" {
		t.Fatalf("CAIS01 gravado: %s", c9.linhas["ESPACO|CAIS01"].Dados)
	}
	if c9.posicoes["estado|0"].Posicao != m4.Posicao || c9.posicoes["alertas|0"].Posicao != m4.Posicao+1 {
		t.Fatalf("posições: %+v (esperado estado %d, alertas %d)", c9.posicoes, m4.Posicao, m4.Posicao+1)
	}
	if ml.pers.Pendentes() != 0 {
		t.Fatal("depois de gravar não devia haver pendentes")
	}
	if err := ml.pers.Despejar(context.Background()); err != nil || len(c9.lotes) != 1 {
		t.Fatalf("sem nada pendente não vai nada ao C9: %d lotes", len(c9.lotes))
	}
}

// Com o C9 em baixo as leituras continuam a sair da memória; quando volta, a persistência recupera tudo.
func TestPersistenciaComC9EmBaixoLeiturasContinuamERecupera(t *testing.T) {
	c9 := novoC9Projecoes()
	c9.falhar = true
	ml := modeloTeste(c9)
	ml.Tratar(context.Background(), espacoMsg(t, "CAIS01", mensagens.EspacoOcupado))
	if err := ml.pers.Despejar(context.Background()); err == nil {
		t.Fatal("esperado erro com o C9 em baixo")
	}
	ml.Tratar(context.Background(), espacoMsg(t, "CAIS02", mensagens.EspacoOcupado))
	if len(ml.proj.Listar(projEspaco)) != 2 {
		t.Fatal("as leituras deviam continuar a sair da memória")
	}
	ml.pers.Despejar(context.Background())
	if ml.pers.Pendentes() != 2 {
		t.Fatalf("pendentes com o C9 em baixo: %d", ml.pers.Pendentes())
	}

	c9.mu.Lock()
	c9.falhar = false
	c9.mu.Unlock()
	if err := ml.pers.Despejar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c9.linhas) != 2 || ml.pers.Pendentes() != 0 {
		t.Fatalf("depois de recuperar: %d linhas, %d pendentes", len(c9.linhas), ml.pers.Pendentes())
	}
}

// Uma alteração que chega enquanto o lote está a ser gravado não se perde.
func TestPersistenciaAlteracaoDuranteAGravacaoFica(t *testing.T) {
	c9 := novoC9Projecoes()
	ml := modeloTeste(c9)
	ml.Tratar(context.Background(), espacoMsg(t, "CAIS01", mensagens.EspacoOcupado))
	tarde := espacoMsg(t, "CAIS01", mensagens.EspacoLivre)
	uma := sync.Once{}
	c9.antes = func() { uma.Do(func() { ml.Tratar(context.Background(), tarde) }) }
	ml.pers.Despejar(context.Background())
	if ml.pers.Pendentes() != 1 {
		t.Fatalf("a alteração tardia devia ficar pendente: %d", ml.pers.Pendentes())
	}
	c9.antes = nil
	ml.pers.Despejar(context.Background())
	if campo(t, c9.linhas["ESPACO|CAIS01"].Dados, "estado") != "LIVRE" || c9.posicoes["estado|0"].Posicao != tarde.Posicao {
		t.Fatalf("C9 depois: %s %+v", c9.linhas["ESPACO|CAIS01"].Dados, c9.posicoes)
	}
}

func TestPersistenciaLoteCheioAcordaOCicloAntesDoSegundo(t *testing.T) {
	c9 := novoC9Projecoes()
	ml := modeloTeste(c9)
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	go ml.pers.Executar(ctx)
	for i := 0; i < maxLote; i++ {
		ml.Tratar(context.Background(), espacoMsg(t, fmt.Sprintf("E%03d", i), mensagens.EspacoOcupado))
	}
	limite := time.Now().Add(2 * time.Second)
	for ml.pers.Pendentes() != 0 {
		if time.Now().After(limite) {
			t.Fatalf("o lote cheio não foi gravado sem o relógio avançar: %d pendentes", ml.pers.Pendentes())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTratarDifundeSoQuandoMuda(t *testing.T) {
	ml := modeloTeste(novoC9Projecoes())
	ch, cancelar := ml.difusor.Subscrever()
	defer cancelar()
	m := espacoMsg(t, "CAIS01", mensagens.EspacoOcupado)
	ml.Tratar(context.Background(), m)
	ml.Tratar(context.Background(), m)
	ev := <-ch
	if ev.Tipo != projEspaco || campo(t, ev.Dados, "estado") != "OCUPADO" {
		t.Fatalf("evento: %s %s", ev.Tipo, ev.Dados)
	}
	select {
	case ev := <-ch:
		t.Fatalf("a mesma mensagem não devia ser difundida duas vezes: %s", ev.Dados)
	default:
	}
}

func TestLimparRetiraDaMemoriaDoC9EDosBrowsers(t *testing.T) {
	c9 := novoC9Projecoes()
	ml := modeloTeste(c9)
	ml.Tratar(context.Background(), atribuicaoMsg(t, "A1", mensagens.AtribuicaoTerminada))
	ml.pers.Despejar(context.Background())
	ch, cancelar := ml.difusor.Subscrever()
	defer cancelar()

	ml.rel.(*relogio.Falso).Avancar(25 * time.Hour)
	if n := ml.Limpar(); n != 1 {
		t.Fatalf("limpas: %d", n)
	}
	ev := <-ch
	if ev.Tipo != projAtribuicao || campo(t, ev.Dados, "removido") != true || campo(t, ev.Dados, "chave") != "A1" {
		t.Fatalf("evento de remoção: %s %s", ev.Tipo, ev.Dados)
	}
	ml.pers.Despejar(context.Background())
	if _, ok := c9.linhas["ATRIBUICAO|A1"]; ok || ml.proj.Quantos(projAtribuicao) != 0 {
		t.Fatal("a atribuição terminada devia sair da memória e do C9")
	}
}

// Arranque: o que foi gravado volta à memória e as posições continuam de onde ficaram.
func TestCarregarDoC9ReporMemoriaEPosicoes(t *testing.T) {
	c9 := novoC9Projecoes()
	antes := modeloTeste(c9)
	m := espacoMsg(t, "CAIS01", mensagens.EspacoOcupado)
	antes.Tratar(context.Background(), m)
	antes.pers.Despejar(context.Background())
	c9.posicoes["outro-topico|0"] = acessobd.PosicaoTopico{Topico: "outro-topico", Posicao: 99}

	proj := NovasProjecoes()
	pos, n, err := CarregarDoC9(context.Background(), c9, proj)
	if err != nil || n != 1 {
		t.Fatalf("carregar: %d %v", n, err)
	}
	if d, ok := proj.Obter(projEspaco, "CAIS01"); !ok || campo(t, d, "estado") != "OCUPADO" {
		t.Fatalf("memória depois de carregar: %s", d)
	}
	if pos[mensagens.TopicoEstado][0] != m.Posicao || pos["outro-topico"] != nil {
		t.Fatalf("posições: %v", pos)
	}
}

func TestCarregarDoC9SemEspacosComecaDoInicio(t *testing.T) {
	c9 := novoC9Projecoes()
	c9.posicoes["estado|0"] = acessobd.PosicaoTopico{Topico: mensagens.TopicoEstado, Posicao: 500}
	pos, _, err := CarregarDoC9(context.Background(), c9, NovasProjecoes())
	if err != nil || len(pos) != 0 {
		t.Fatalf("sem projeção ESPACO as posições não servem (tudo desde o início): %v %v", pos, err)
	}
}

// As rotas leem do modelo de leitura real.
func TestRotasLeemDasProjecoes(t *testing.T) {
	ml := modeloTeste(novoC9Projecoes())
	ml.Tratar(context.Background(), espacoMsg(t, "CAIS01", mensagens.EspacoOcupado))
	ml.Tratar(context.Background(), espacoMsg(t, "CAIS02", mensagens.EspacoLivre))
	h := novoRouter(depsTeste(&comandosFalsos{}, ml.proj))
	w := pedir(t, h, "GET", "/api/estado", "")
	var corpo struct {
		Espacos []json.RawMessage `json:"espacos"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &corpo); err != nil || len(corpo.Espacos) != 2 {
		t.Fatalf("/api/estado: %d %s", w.Code, w.Body.String())
	}
}
