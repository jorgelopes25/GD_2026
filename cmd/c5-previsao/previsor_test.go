package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func envelope(t *testing.T, tipo string, payload any) mensagens.Envelope {
	t.Helper()
	env, err := mensagens.NovoEnvelope(tipo, "teste", "teste", payload, agoraT)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func elementoEspaco(t *testing.T, id string, tipo mensagens.TipoEspaco, op mensagens.EstadoOperacional, versao int, removido bool) mensagens.Envelope {
	t.Helper()
	dados, _ := json.Marshal(mensagens.Espaco{EspacoID: id, Tipo: tipo, Designacao: id, Zona: "NORTE", Capacidade: 1,
		TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano}, EstadoOperacional: op})
	return envelope(t, mensagens.TipoElementoConfiguracao, mensagens.ElementoConfiguracao{
		Tipo: mensagens.ElementoEspaco, ID: id, Versao: versao, Removido: removido, Dados: dados})
}

func estadoEspaco(t *testing.T, id string, estado mensagens.EstadoEspaco) mensagens.Envelope {
	return envelope(t, mensagens.TipoEstadoEspaco, mensagens.EstadoEspacoMsg{EspacoID: id, Estado: estado,
		SyncStatus: mensagens.SincSincronizado, AlteradoEm: agoraT})
}

func aplicar(t *testing.T, f func(mensagens.Envelope) error, env mensagens.Envelope) {
	t.Helper()
	if err := f(env); err != nil {
		t.Fatal(err)
	}
}

// memoriaTeste: 4 cais (CAIS04 em manutenção), 1 lugar; CAIS01 e CAIS04 ocupados, LUG001 ocupado.
func memoriaTeste(t *testing.T) *Memoria {
	m := NovaMemoria()
	for i := 1; i <= 4; i++ {
		op := mensagens.OperacionalAtivo
		if i == 4 {
			op = mensagens.OperacionalManutencao
		}
		aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, fmt.Sprintf("CAIS%02d", i), mensagens.EspacoCais, op, 1, false))
	}
	aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, "LUG001", mensagens.EspacoLugar, mensagens.OperacionalAtivo, 1, false))
	for _, id := range []string{"CAIS01", "CAIS04", "LUG001"} {
		aplicar(t, m.AplicarEstado, estadoEspaco(t, id, mensagens.EspacoOcupado))
	}
	return m
}

func TestMemoriaContaSoCaisAtivos(t *testing.T) {
	e := memoriaTeste(t).Entrada(agoraT)
	if e.Capacidade != 3 {
		t.Fatalf("capacidade %d; esperado 3 (CAIS04 em manutenção, LUG001 não é cais)", e.Capacidade)
	}
	n := 0
	for id, ocupado := range e.Ocupados {
		if ocupado {
			n++
			if id != "CAIS01" {
				t.Fatalf("ocupado inesperado: %s", id)
			}
		}
	}
	if n != 1 {
		t.Fatalf("ocupados %v", e.Ocupados)
	}
}

func TestMemoriaAcompanhaATopologia(t *testing.T) {
	m := memoriaTeste(t)
	// Versão antiga é ignorada; nova versão põe CAIS04 ativo; CAIS03 é removido; CAIS02 passa a lugar.
	aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, "CAIS01", mensagens.EspacoCais, mensagens.OperacionalFechado, 1, false))
	aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, "CAIS04", mensagens.EspacoCais, mensagens.OperacionalAtivo, 2, false))
	aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, "CAIS03", mensagens.EspacoCais, mensagens.OperacionalAtivo, 2, true))
	aplicar(t, m.AplicarConfiguracao, elementoEspaco(t, "CAIS02", mensagens.EspacoLugar, mensagens.OperacionalAtivo, 2, false))
	e := m.Entrada(agoraT)
	if e.Capacidade != 2 || !e.Ocupados["CAIS01"] || !e.Ocupados["CAIS04"] {
		t.Fatalf("entrada: capacidade %d, ocupados %v; esperado CAIS01 e CAIS04, ambos ocupados", e.Capacidade, e.Ocupados)
	}
}

func TestMemoriaGuardaAUltimaEscalaEEsqueceAsAntigas(t *testing.T) {
	m := NovaMemoria()
	aplicar(t, m.AplicarEscala, envelope(t, mensagens.TipoEscala, escala("S1", 10, 20)))
	aplicar(t, m.AplicarEscala, envelope(t, mensagens.TipoEscala, escala("S1", 30, 40))) // alterada
	aplicar(t, m.AplicarEscala, envelope(t, mensagens.TipoEscala, escala("JA_PARTIU", -60, -5)))
	aplicar(t, m.AplicarEscala, envelope(t, mensagens.TipoEscala, escala("ANTIGA", -3000, -2000)))
	e := m.Entrada(agoraT)
	if len(e.Escalas) != 1 || e.Escalas[0].ServicoID != "S1" || !e.Escalas[0].ChegadaPrevista.Equal(min_(30)) {
		t.Fatalf("escalas: %+v", e.Escalas)
	}
	m.mu.Lock()
	_, antiga := m.escalas["ANTIGA"]
	_, partiu := m.escalas["JA_PARTIU"]
	m.mu.Unlock()
	if antiga || !partiu {
		t.Fatalf("a escala de há mais de 24 h devia sair da memória e a recente ficar (antiga %v, partiu %v)", antiga, partiu)
	}
}

func TestMemoriaIgnoraOEstadoDoParque(t *testing.T) {
	m := NovaMemoria()
	env := envelope(t, mensagens.TipoEstadoParque, mensagens.EstadoParqueMsg{ParqueID: "CCTB", Ocupados: 3, Capacidade: 60, AlteradoEm: agoraT})
	if err := m.AplicarEstado(env); err != nil {
		t.Fatal(err)
	}
	if err := m.AplicarEscala(envelope(t, mensagens.TipoEscala, mensagens.Escala{})); err == nil {
		t.Fatal("escala sem servico_id devia ser recusada")
	}
}

type c9Falso struct {
	mu       sync.Mutex
	gravadas []acessobd.GravarPrevisaoParams
	chaves   []string
	falhar   error
}

func (c *c9Falso) Executar(_ context.Context, operacao, chave string, params, _ any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if operacao != "previsao.gravar" || chave == "" {
		return fmt.Errorf("%w: %s %q", acessobd.ErrInvalido, operacao, chave)
	}
	if c.falhar != nil {
		return c.falhar
	}
	c.gravadas = append(c.gravadas, params.(acessobd.GravarPrevisaoParams))
	c.chaves = append(c.chaves, chave)
	return nil
}

type publicacao struct {
	topico, chave, tipo string
	payload             any
}

type produtorFalso struct {
	mu     sync.Mutex
	feitas []publicacao
	falhar error
}

func (p *produtorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.falhar != nil {
		return mensagens.Envelope{}, p.falhar
	}
	p.feitas = append(p.feitas, publicacao{topico, chave, tipo, payload})
	return mensagens.Envelope{}, nil
}

func previsorTeste(t *testing.T, mem *Memoria) (*Previsor, *c9Falso, *produtorFalso, *relogio.Falso) {
	c9, pub, rel := &c9Falso{}, &produtorFalso{}, relogio.NovoFalso(agoraT)
	p := NovoPrevisor(mem, c9, pub, rel, slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo(), horizontesPadrao, 0.9)
	return p, c9, pub, rel
}

func TestCicloGravaEPublica(t *testing.T) {
	mem := memoriaTeste(t)
	aplicar(t, mem.AplicarEscala, envelope(t, mensagens.TipoEscala, escala("C1", 5, 100)))
	p, c9, pub, _ := previsorTeste(t, mem)
	if err := p.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pub.feitas) != 1 || pub.feitas[0].topico != mensagens.TopicoPrevisoes || pub.feitas[0].chave != "TIPO:CAIS" ||
		pub.feitas[0].tipo != mensagens.TipoPrevisao {
		t.Fatalf("publicações: %+v", pub.feitas)
	}
	prev := pub.feitas[0].payload.(mensagens.Previsao)
	if prev.TipoEspaco != mensagens.EspacoCais || !prev.CalculadaEm.Equal(agoraT) || len(prev.Pontos) != 3 ||
		prev.Pontos[0].OcupacaoPrevista != 2 || prev.Pontos[0].Capacidade != 3 {
		t.Fatalf("previsão: %+v", prev)
	}
	if len(c9.gravadas) != 1 || c9.gravadas[0].HorizonteMin != 60 || !c9.gravadas[0].CalculadaEm.Equal(agoraT) {
		t.Fatalf("gravado: %+v", c9.gravadas)
	}
	var lida mensagens.Previsao
	if err := json.Unmarshal(c9.gravadas[0].Resultado, &lida); err != nil || lida.PrevisaoID != prev.PrevisaoID || len(lida.Pontos) != 3 {
		t.Fatalf("resultado gravado: %s (%v)", c9.gravadas[0].Resultado, err)
	}
}

func TestCicloPublicaMesmoSeOC9Falhar(t *testing.T) {
	p, c9, pub, _ := previsorTeste(t, memoriaTeste(t))
	c9.falhar = acessobd.ErrTimeout
	if err := p.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pub.feitas) != 1 {
		t.Fatalf("a previsão devia sair mesmo sem registo: %+v", pub.feitas)
	}
}

func TestCicloFalhaDePublicacaoEErro(t *testing.T) {
	p, _, pub, _ := previsorTeste(t, memoriaTeste(t))
	pub.falhar = errors.New("kafka em baixo")
	if err := p.Ciclo(context.Background()); err == nil {
		t.Fatal("esperado erro")
	}
}

func TestCicloSemCaisNaoPublica(t *testing.T) {
	p, c9, pub, _ := previsorTeste(t, NovaMemoria())
	if err := p.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(pub.feitas) != 0 || len(c9.gravadas) != 0 {
		t.Fatalf("sem cais não há previsão: %+v %+v", pub.feitas, c9.gravadas)
	}
}

// Executar faz um ciclo logo e depois um por período.
func TestExecutarCicloNoArranqueEPorPeriodo(t *testing.T) {
	p, _, pub, rel := previsorTeste(t, memoriaTeste(t))
	ctx, cancelar := context.WithCancel(context.Background())
	feito := make(chan error, 1)
	go func() { feito <- p.Executar(ctx, 30*time.Second) }()
	esperar := func(n int) {
		t.Helper()
		limite := time.Now().Add(2 * time.Second)
		for {
			pub.mu.Lock()
			k := len(pub.feitas)
			pub.mu.Unlock()
			if k >= n {
				return
			}
			if time.Now().After(limite) {
				t.Fatalf("publicações %d; esperadas %d", k, n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	esperar(1)
	rel.Avancar(30 * time.Second)
	esperar(2)
	rel.Avancar(30 * time.Second)
	esperar(3)
	cancelar()
	if err := <-feito; !errors.Is(err, context.Canceled) {
		t.Fatalf("fim: %v", err)
	}
}

func TestLerHorizontes(t *testing.T) {
	hs, err := lerHorizontes(" 15m, 30m ,1h ")
	if err != nil || fmt.Sprint(hs) != "[15m0s 30m0s 1h0m0s]" {
		t.Fatalf("%v %v", hs, err)
	}
	for _, mau := range []string{"", "15", "0m", "-5m", "90s", "15m,15m", "abc"} {
		if _, err := lerHorizontes(mau); err == nil {
			t.Errorf("lerHorizontes(%q) devia falhar", mau)
		}
	}
}
