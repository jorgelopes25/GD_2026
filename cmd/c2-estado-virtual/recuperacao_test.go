package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// capacidadeRecuperacao é pequena para o parque encher e haver entradas recusadas no histórico.
const capacidadeRecuperacao = 4

// historicoEventos gera um tópico eventos-validados com 2 partições (chave = espaço), determinista, com o que
// aparece na prática: ocupações e libertações repetidas, entradas com o parque cheio, eventos duplicados, fora de
// sequência, de espaços desconhecidos e uma mensagem ilegível.
func historicoEventos(t *testing.T, n int) []kafka.Mensagem {
	t.Helper()
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	r := rand.New(rand.NewPCG(19, 2026))
	cais := []string{"CAIS01", "CAIS02", "CAIS03", "LUG001", "LUG002"}
	posicao := map[int32]int64{}
	var log []kafka.Mensagem
	acrescentar := func(env mensagens.Envelope, espaco string) {
		particao := int32(0)
		if strings.HasPrefix(espaco, "LUG") {
			particao = 1
		}
		log = append(log, kafka.Mensagem{Topico: mensagens.TopicoEventosValidados, Particao: particao,
			Posicao: posicao[particao], Chave: espaco, Envelope: env})
		posicao[particao]++
	}
	var anteriores []mensagens.EventoValidado
	for i := 0; i < n; i++ {
		em := t0.Add(time.Duration(i) * time.Second)
		var ev mensagens.EventoValidado
		switch sorte := r.IntN(100); {
		case sorte < 45:
			espaco := cais[r.IntN(len(cais))]
			tipo := mensagens.EventoOcupacao
			if r.IntN(2) == 0 {
				tipo = mensagens.EventoLibertacao
			}
			ev.EventoFisico = mensagens.EventoFisico{FonteID: "SENSOR-" + espaco, EspacoID: espaco, TipoEvento: tipo}
		case sorte < 85:
			tipo := mensagens.EventoEntrada
			if r.IntN(5) < 2 {
				tipo = mensagens.EventoSaida
			}
			ev.EventoFisico = mensagens.EventoFisico{FonteID: "CANCELA-N", EspacoID: "ACESSO-N", TipoEvento: tipo}
		case sorte < 92 && len(anteriores) > 0:
			// Duplicado: o mesmo evento outra vez.
			ev = anteriores[r.IntN(len(anteriores))]
			env, err := mensagens.NovoEnvelope(mensagens.TipoEventoValidado, "c1-aquisicao", "teste", ev, em)
			if err != nil {
				t.Fatal(err)
			}
			acrescentar(env, ev.EspacoID)
			continue
		case sorte < 96:
			// Fora de sequência: carimbo uma hora antes.
			ev.EventoFisico = mensagens.EventoFisico{FonteID: "SENSOR-CAIS01", EspacoID: "CAIS01", TipoEvento: mensagens.EventoLibertacao}
			em = em.Add(-time.Hour)
		case sorte < 99:
			ev.EventoFisico = mensagens.EventoFisico{FonteID: "SENSOR-X", EspacoID: "CAIS99", TipoEvento: mensagens.EventoOcupacao}
		default:
			acrescentar(mensagens.Envelope{Tipo: "lixo", Payload: []byte(`{`)}, "CAIS01")
			continue
		}
		ev.EventoID = fmt.Sprintf("EV%05d", i)
		ev.Timestamp, ev.RecebidoEm, ev.ValidadoEm = em, em, em
		env, err := mensagens.NovoEnvelope(mensagens.TipoEventoValidado, "c1-aquisicao", "teste", ev, em)
		if err != nil {
			t.Fatal(err)
		}
		acrescentar(env, ev.EspacoID)
		anteriores = append(anteriores, ev)
	}
	return log
}

// processo é um arranque do C2 sobre um C9 que sobrevive aos arranques.
type processo struct {
	a   *Aplicador
	pub *produtorFalso
	reg *metricas.Registo
}

func novoProcesso(t *testing.T, c9 *c9Falso) *processo {
	t.Helper()
	p := &processo{pub: &produtorFalso{}, reg: metricas.Novo()}
	p.a = NovoAplicador(c9, p.pub, topologiaTeste(t, capacidadeRecuperacao),
		relogio.NovoFalso(time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)),
		slog.New(slog.NewTextHandler(io.Discard, nil)), p.reg)
	return p
}

// consumir imita o consumidor com ComPosicoes: em cada partição começa em pos+1 (no início, se não houver
// posição) e para depois de `ate` mensagens tratadas (ate < 0: até ao fim). Repete os erros, como o consumidor.
func (p *processo) consumir(t *testing.T, log []kafka.Mensagem, pos map[int32]int64, ate int) int {
	t.Helper()
	tratadas := 0
	for _, m := range log {
		if ultima, existe := pos[m.Particao]; existe && m.Posicao <= ultima {
			continue
		}
		if ate >= 0 && tratadas == ate {
			break
		}
		for tentativa := 0; ; tentativa++ {
			err := p.a.Tratar(context.Background(), m)
			if err == nil || errors.Is(err, kafka.ErrDescartar) {
				break
			}
			if tentativa == 3 {
				t.Fatalf("mensagem %d@%d falha sempre: %v", m.Particao, m.Posicao, err)
			}
		}
		tratadas++
	}
	return tratadas
}

// arrancar faz o que o main faz no modo normal: Arrancar e ler as posições guardadas no C9.
func (p *processo) arrancar(t *testing.T) map[int32]int64 {
	t.Helper()
	if err := p.a.Arrancar(context.Background()); err != nil {
		t.Fatalf("arrancar: %v", err)
	}
	pos, err := p.a.Posicoes(context.Background())
	if err != nil {
		t.Fatalf("posições: %v", err)
	}
	return pos[mensagens.TopicoEventosValidados]
}

// fotografia é o que scripts/comparar_estado.sh exporta: estado de cada espaço (sem atualizado_em) e ocupação do
// parque, mais as posições.
func fotografia(c *c9Falso) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var linhas []string
	for id, e := range c.espacos {
		ultimo, em := "NULL", "NULL"
		if e.UltimoEventoID != nil {
			ultimo = *e.UltimoEventoID
		}
		if e.UltimoEventoEm != nil {
			em = e.UltimoEventoEm.UTC().Format(time.RFC3339Nano)
		}
		linhas = append(linhas, fmt.Sprintf("%s\t%s\t%s\t%s", id, e.Estado, ultimo, em))
	}
	sort.Strings(linhas)
	linhas = append(linhas, fmt.Sprintf("parque %s ocupados=%d capacidade=%d", c.parque.ParqueID, c.parque.Ocupados, c.parque.Capacidade))
	linhas = append(linhas, fmt.Sprintf("posicoes %v", c.posicoes))
	return strings.Join(linhas, "\n")
}

// execucaoContinua aplica o histórico todo sem paragens e devolve o C9 e o processo.
func execucaoContinua(t *testing.T, log []kafka.Mensagem) (*c9Falso, *processo) {
	t.Helper()
	c9 := novoC9Falso()
	p := novoProcesso(t, c9)
	p.consumir(t, log, p.arrancar(t), -1)
	return c9, p
}

func TestHistoricoDeTesteTemOsCasosDificeis(t *testing.T) {
	_, p := execucaoContinua(t, historicoEventos(t, 400))
	motivos := map[mensagens.MotivoAnomalia]int{}
	for _, an := range anomaliasPublicadas(p.pub.desde(0)) {
		motivos[an.Motivo]++
	}
	for _, m := range []mensagens.MotivoAnomalia{mensagens.MotivoCapacidadeExcedida, mensagens.MotivoForaDeSequencia, mensagens.MotivoTransicaoInvalida} {
		if motivos[m] == 0 {
			t.Errorf("o histórico de teste não produz %s; anomalias: %v", m, motivos)
		}
	}
	if p.reg.Instantaneo()["duplicados_bd"] == nil {
		t.Errorf("o histórico de teste não tem duplicados: %v", p.reg.Instantaneo())
	}
}

// Aceitação (a): depois de uma paragem, o C2 retoma exatamente de onde estava — o estado final é o mesmo de uma
// execução sem paragens, e nenhum evento é aplicado duas vezes.
func TestRetomaAposParagemIgualAExecucaoContinua(t *testing.T) {
	log := historicoEventos(t, 400)
	continuo, _ := execucaoContinua(t, log)

	for _, paragem := range []int{0, 1, 37, 200, 399} {
		t.Run(fmt.Sprintf("paragem_%d", paragem), func(t *testing.T) {
			c9 := novoC9Falso()
			antes := novoProcesso(t, c9)
			antes.consumir(t, log, antes.arrancar(t), paragem)

			// Novo processo: memória vazia, o mesmo C9; o consumidor começa nas posições guardadas.
			depois := novoProcesso(t, c9)
			pos := depois.arrancar(t)
			depois.consumir(t, log, pos, -1)

			if got, want := fotografia(c9), fotografia(continuo); got != want {
				t.Fatalf("estado depois de retomar difere da execução contínua:\n--- retomado\n%s\n--- contínuo\n%s", got, want)
			}
		})
	}
}

// A retoma não volta a pedir ao C9 nenhum evento já registado: cada evento do histórico chega ao C9 uma vez
// (mais as repetições que o próprio histórico tem).
func TestRetomaNaoReaplicaEventosJaRegistados(t *testing.T) {
	log := historicoEventos(t, 300)
	c9 := novoC9Falso()
	antes := novoProcesso(t, c9)
	tratadas := antes.consumir(t, log, antes.arrancar(t), 150)
	depois := novoProcesso(t, c9)
	tratadas += depois.consumir(t, log, depois.arrancar(t), -1)
	if tratadas != len(log) {
		t.Fatalf("mensagens tratadas nos dois processos = %d; esperado %d (cada uma uma vez)", tratadas, len(log))
	}
}

// O processo novo publica o estado completo ao arrancar, para quem perdeu publicações durante a paragem.
func TestRetomaPublicaEstadoCompletoAoArrancar(t *testing.T) {
	log := historicoEventos(t, 100)
	c9 := novoC9Falso()
	antes := novoProcesso(t, c9)
	antes.consumir(t, log, antes.arrancar(t), -1)
	depois := novoProcesso(t, c9)
	depois.arrancar(t)
	espacos, parques := 0, 0
	for _, p := range depois.pub.desde(0) {
		switch p.tipo {
		case mensagens.TipoEstadoEspaco:
			espacos++
		case mensagens.TipoEstadoParque:
			parques++
		}
	}
	if espacos != len(depois.a.top.Espacos()) || parques != 1 {
		t.Fatalf("publicações ao arrancar: %d espaços (esperado %d), %d parques", espacos, len(depois.a.top.Espacos()), parques)
	}
}

func carregadorDeLista(log []kafka.Mensagem) Carregador {
	return func(ctx context.Context, f func(kafka.Mensagem) error) (map[string]map[int32]int64, error) {
		pos := map[int32]int64{}
		for _, m := range log {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := f(m); err != nil {
				return nil, err
			}
			pos[m.Particao] = m.Posicao
		}
		return map[string]map[int32]int64{mensagens.TopicoEventosValidados: pos}, nil
	}
}

// Aceitação (b): apagar a projeção e reconstruí-la a partir de eventos-validados dá um resultado idêntico.
func TestReconstrucaoIgualAoEstadoIncremental(t *testing.T) {
	log := historicoEventos(t, 400)
	c9, incremental := execucaoContinua(t, log)
	antes := fotografia(c9)
	if len(anomaliasPublicadas(incremental.pub.desde(0))) == 0 {
		t.Fatal("o histórico de teste devia produzir anomalias")
	}

	p := novoProcesso(t, c9)
	pos, resumo, err := Reconstruir(context.Background(), p.a, carregadorDeLista(log), p.a.log)
	if err != nil {
		t.Fatalf("reconstruir: %v", err)
	}
	if depois := fotografia(c9); depois != antes {
		t.Fatalf("estado reconstruído difere do incremental:\n--- reconstruído\n%s\n--- incremental\n%s", depois, antes)
	}
	if resumo.EventosRelidos != len(log) {
		t.Errorf("eventos relidos = %d; esperado %d", resumo.EventosRelidos, len(log))
	}
	if resumo.Ocupados != c9.parque.Ocupados {
		t.Errorf("ocupados no resumo = %d; no C9 = %d", resumo.Ocupados, c9.parque.Ocupados)
	}
	// As posições devolvidas são as do fim do tópico (incluindo mensagens ilegíveis, que o C9 não regista).
	fim := map[int32]int64{}
	for _, m := range log {
		fim[m.Particao] = m.Posicao
	}
	if fmt.Sprint(pos[mensagens.TopicoEventosValidados]) != fmt.Sprint(fim) {
		t.Errorf("posições devolvidas %v; fim do tópico %v", pos, fim)
	}

	// Durante a reconstrução não sai nada para jusante: só o estado completo, uma vez, no fim.
	pubs := p.pub.desde(0)
	if n := len(anomaliasPublicadas(pubs)); n != 0 {
		t.Errorf("a reconstrução publicou %d anomalias; não devia publicar nenhuma", n)
	}
	if want := len(p.a.top.Espacos()) + 1; len(pubs) != want {
		t.Errorf("a reconstrução publicou %d mensagens; esperado %d (estado completo uma vez)", len(pubs), want)
	}

	// Depois, o modo normal publica outra vez.
	n := p.pub.total()
	extra := mensagens.EventoValidado{EventoFisico: mensagens.EventoFisico{EventoID: "DEPOIS", FonteID: "SENSOR-CAIS12",
		EspacoID: "CAIS12", TipoEvento: mensagens.EventoOcupacao, Timestamp: time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)}}
	if err := p.a.Aplicar(context.Background(), extra, mensagens.TopicoEventosValidados, 0, 10_000); err != nil {
		t.Fatal(err)
	}
	if e := estadosPublicados(p.pub.desde(n), "CAIS12"); len(e) != 1 || e[0].Estado != mensagens.EspacoOcupado {
		t.Fatalf("depois da reconstrução o evento novo não foi publicado: %+v", e)
	}
}

// Uma falha passageira do C9 a meio da reconstrução é repetida, não aborta, e o resultado é o mesmo.
func TestReconstrucaoRepeteFalhaPassageiraDoC9(t *testing.T) {
	log := historicoEventos(t, 120)
	c9, _ := execucaoContinua(t, log)
	antes := fotografia(c9)

	p := novoProcesso(t, c9)
	c9.mu.Lock()
	c9.falhar = acessobd.ErrTimeout
	c9.mu.Unlock()
	if _, _, err := Reconstruir(context.Background(), p.a, carregadorDeLista(log), p.a.log); err != nil {
		t.Fatalf("reconstruir com uma falha passageira: %v", err)
	}
	if depois := fotografia(c9); depois != antes {
		t.Fatalf("estado reconstruído difere depois de uma falha passageira:\n%s\n---\n%s", depois, antes)
	}
}

func TestReconstrucaoExigeConfirmacao(t *testing.T) {
	casos := []struct {
		reconstruir bool
		confirmacao string
		recusa      bool
	}{
		{false, "", false},
		{true, "", true},
		{true, "SIM", true},
		{true, "true", true},
		{true, "sim", false},
	}
	for _, c := range casos {
		err := confirmarReconstrucao(c.reconstruir, c.confirmacao)
		if (err != nil) != c.recusa {
			t.Errorf("confirmarReconstrucao(%v, %q) = %v; recusa esperada %v", c.reconstruir, c.confirmacao, err, c.recusa)
		}
	}
}
