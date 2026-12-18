package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// publicacao regista o que o publicador enviou ao produtor.
type publicacao struct {
	topico, chave, tipo string
	payload             any
}

// produtorFalso guarda as publicações em vez de as enviar ao Kafka.
type produtorFalso struct {
	mu     sync.Mutex
	feitas []publicacao
}

func (p *produtorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.feitas = append(p.feitas, publicacao{topico, chave, tipo, payload})
	return mensagens.Envelope{}, nil
}

func (p *produtorFalso) lista() []publicacao {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]publicacao(nil), p.feitas...)
}

func newRegistoTeste() *metricas.Registo { return metricas.Novo() }

func contextoDeTeste() context.Context { return context.Background() }

// cadeiaDeTeste liga a cadeia real (validador, passagens e publicador) a um produtor falso.
// O relógio é o real, porque os eventos destes testes são gerados com o instante de agora.
func cadeiaDeTeste(t *testing.T, cap int, produtor PublicadorKafka) (*Rececao, *Cadeia, *metricas.Registo) {
	entrada := make(chan Item, cap)
	reg := metricas.Novo()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := novaRececao(entrada, 8192, relogio.Real(), reg, log)
	inv := inventarioDeTeste(t)
	cfg := ConfigValidacao{ToleranciaFuturo: 2 * time.Second, IdadeMaxima: 24 * time.Hour, Rel: relogio.Real()}
	cad := novaCadeia(entrada, cap, log, novoPublicador(produtor, reg, log),
		&Validador{Inventario: inv, Config: cfg, Reg: reg},
		&Passagem{NomeFiltro: "deduplicador"},
		&Passagem{NomeFiltro: "ordenador"},
	)
	return rec, cad, reg
}

// eventoAgora é um evento válido com o instante de agora, para o validador o aceitar.
func eventoAgora() string {
	return `{"evento_id":"EVT001","fonte_id":"SENSOR-CAIS01","espaco_id":"CAIS01","viatura_id":null,"tipo_evento":"OCUPACAO","estado":"OCUPADO","timestamp":"` +
		time.Now().UTC().Format(time.RFC3339Nano) + `"}`
}

func TestCadeiaPublicaEventosComChaveEspacoEAnomaliasDeJSON(t *testing.T) {
	prod := &produtorFalso{}
	rec, cad, _ := cadeiaDeTeste(t, 10, prod)
	feita := cad.Executar(context.Background())

	pedidoPost(rec, eventoAgora())
	pedidoPost(rec, `{nao json`)
	rec.Fechar()

	select {
	case <-feita:
	case <-time.After(5 * time.Second):
		t.Fatal("a cadeia não terminou depois de fechar a entrada")
	}

	var eventos, anomalias []publicacao
	for _, p := range prod.lista() {
		switch p.topico {
		case mensagens.TopicoEventosValidados:
			eventos = append(eventos, p)
		case mensagens.TopicoAnomalias:
			anomalias = append(anomalias, p)
		}
	}
	if len(eventos) != 1 || len(anomalias) != 1 {
		t.Fatalf("eventos=%d anomalias=%d; esperado 1 e 1", len(eventos), len(anomalias))
	}

	ev := eventos[0]
	if ev.chave != "CAIS01" || ev.tipo != mensagens.TipoEventoValidado {
		t.Fatalf("evento publicado com chave %q tipo %q", ev.chave, ev.tipo)
	}
	validado := ev.payload.(*mensagens.EventoValidado)
	if validado.EventoID != "EVT001" || validado.RecebidoEm.IsZero() || validado.ValidadoEm.IsZero() {
		t.Fatalf("evento validado incompleto: %+v", validado)
	}

	an := anomalias[0]
	if an.chave != "desconhecida" || an.tipo != mensagens.TipoAnomalia {
		t.Fatalf("anomalia com chave %q tipo %q", an.chave, an.tipo)
	}
	a := an.payload.(mensagens.Anomalia)
	if a.Motivo != mensagens.MotivoJSONInvalido || a.Origem != origemC1 {
		t.Fatalf("anomalia = motivo %s origem %s", a.Motivo, a.Origem)
	}
	if !json.Valid(a.PayloadOriginal) {
		t.Fatal("payload_original devia ser JSON válido (guarda-se como string quando o original não é JSON)")
	}
}

func TestPararEsvaziaOsCanais(t *testing.T) {
	prod := &produtorFalso{}
	rec, cad, _ := cadeiaDeTeste(t, 100, prod)
	feita := cad.Executar(context.Background())
	for i := 0; i < 50; i++ {
		pedidoPost(rec, eventoAgora())
	}
	rec.Fechar() // para a receção; o que está nos canais tem de sair

	select {
	case <-feita:
	case <-time.After(5 * time.Second):
		t.Fatal("a cadeia não esvaziou os canais")
	}
	if n := len(prod.lista()); n != 50 {
		t.Fatalf("publicados = %d; esperado 50 (nenhuma mensagem pode perder-se na paragem)", n)
	}
}

func TestValidadorPreencheInstantesDaReceção(t *testing.T) {
	prod := &produtorFalso{}
	rec, cad, _ := cadeiaDeTeste(t, 10, prod)
	feita := cad.Executar(context.Background())
	pedidoPost(rec, eventoAgora())
	rec.Fechar()
	<-feita
	ev := prod.lista()[0].payload.(*mensagens.EventoValidado)
	if ev.RecebidoEm.IsZero() || ev.ValidadoEm.Before(ev.RecebidoEm) {
		t.Fatalf("instantes: recebido %s, validado %s", ev.RecebidoEm, ev.ValidadoEm)
	}
}
