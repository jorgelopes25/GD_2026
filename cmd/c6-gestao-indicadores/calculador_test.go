package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

type publicadoFalso struct {
	topico, chave, tipo string
	ind                 mensagens.Indicador
}

type produtorFalso struct {
	mu         sync.Mutex
	publicados []publicadoFalso
	alertas    []mensagens.Alerta
	falhar     int // as próximas n publicações falham
}

func (p *produtorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.falhar > 0 {
		p.falhar--
		return mensagens.Envelope{}, errors.New("broker indisponível")
	}
	if al, ok := payload.(mensagens.Alerta); ok {
		if topico != mensagens.TopicoAlertas || tipo != mensagens.TipoAlerta || chave != al.AlertaID {
			return mensagens.Envelope{}, errors.New("alerta publicado no sítio errado")
		}
		p.alertas = append(p.alertas, al)
		return mensagens.Envelope{}, nil
	}
	ind, _ := payload.(mensagens.Indicador)
	p.publicados = append(p.publicados, publicadoFalso{topico, chave, tipo, ind})
	return mensagens.Envelope{}, nil
}

func TestIndicCicloGravaOLoteEPublicaCadaUm(t *testing.T) {
	rel := relogio.NovoFalso(fimTeste.Add(17 * time.Second)) // 11:00:17 → janela até 11:00:00 (período 60s)
	j := carregarTestdata(t, "testdata/janela_pequena.jsonl")
	bd, pub := novoC9Falso(), &produtorFalso{}
	c := NovoCalculador(j, bd, pub, rel, logMudo(), metricas.Novo(), time.Minute, time.Hour)

	if err := c.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(bd.lotes) != 1 || len(bd.lotes[0]) != 15 || bd.chaves[0] != chaveBDIndicadores {
		t.Fatalf("lotes gravados: %d (chave %v)", len(bd.lotes), bd.chaves)
	}
	if len(pub.publicados) != 15 {
		t.Fatalf("%d publicados, esperava 15", len(pub.publicados))
	}
	for _, p := range pub.publicados {
		if p.topico != mensagens.TopicoIndicadores || p.tipo != mensagens.TipoIndicador ||
			p.chave != mensagens.ChaveIndicador(p.ind.Nome, p.ind.Ambito) {
			t.Errorf("publicação errada: %+v", p)
		}
		if !p.ind.PeriodoFim.Equal(fimTeste) || !p.ind.CalculadoEm.Equal(fimTeste.Add(17*time.Second)) {
			t.Errorf("%s: fim %s, calculado %s", p.chave, p.ind.PeriodoFim, p.ind.CalculadoEm)
		}
	}
	if v := procurar(t, bd.lotes[0], IndTaxaOcupacao, "ESPACO:CAIS01").Valor; v != 75 {
		t.Errorf("CAIS01 gravado com %v", v)
	}
}

func TestIndicCicloPublicaMesmoSemGravar(t *testing.T) {
	rel := relogio.NovoFalso(fimTeste)
	j := carregarTestdata(t, "testdata/janela_pequena.jsonl")
	bd, pub := novoC9Falso(), &produtorFalso{}
	bd.falhar = acessobd.ErrTimeout
	c := NovoCalculador(j, bd, pub, rel, logMudo(), metricas.Novo(), time.Minute, time.Hour)
	if err := c.Ciclo(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(bd.lotes) != 0 || len(pub.publicados) != 15 {
		t.Fatalf("gravados %d, publicados %d", len(bd.lotes), len(pub.publicados))
	}
}

func TestIndicExecutarRepeteACadaPeriodo(t *testing.T) {
	rel := relogio.NovoFalso(fimTeste)
	j := NovaJanela()
	j.Aplicar(mensagens.TopicoEventosValidados, envelope(t, mensagens.TipoEventoValidado, mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{EventoID: "E1", FonteID: "F", EspacoID: "ACESSO-N", TipoEvento: mensagens.EventoEntrada, Timestamp: em("10:30")}}))
	bd, pub := novoC9Falso(), &produtorFalso{}
	c := NovoCalculador(j, bd, pub, rel, logMudo(), metricas.Novo(), time.Minute, time.Hour)
	ctx, cancelar := context.WithCancel(context.Background())
	feito := make(chan error, 1)
	go func() { feito <- c.Executar(ctx) }()

	esperarLotes := func(n int) {
		t.Helper()
		for limite := time.Now().Add(2 * time.Second); time.Now().Before(limite); time.Sleep(5 * time.Millisecond) {
			bd.mu.Lock()
			k := len(bd.lotes)
			bd.mu.Unlock()
			if k >= n {
				return
			}
		}
		t.Fatalf("sem o lote %d", n)
	}
	esperarLotes(1)
	rel.Avancar(time.Minute)
	esperarLotes(2)
	cancelar()
	if err := <-feito; !errors.Is(err, context.Canceled) {
		t.Fatalf("Executar terminou com %v", err)
	}
	bd.mu.Lock()
	defer bd.mu.Unlock()
	if f := bd.lotes[1][0].PeriodoFim; !f.Equal(fimTeste.Add(time.Minute)) {
		t.Errorf("segundo ciclo com fim %s", f)
	}
}
