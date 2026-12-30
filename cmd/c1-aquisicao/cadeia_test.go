package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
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

// cadeiaRealFalsa liga a cadeia real com relogio.Falso e inventário da topologia de referência.
func cadeiaRealFalsa(t *testing.T, t0 time.Time, produtor PublicadorKafka) (*Cadeia, *relogio.Falso) {
	entrada := make(chan Item, 100)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rel := relogio.NovoFalso(t0)
	reg := metricas.Novo()

	// Carregar topologia de referência.
	topo, err := dadosref.LerTopologia("../../dados/topologia_referencia.json")
	if err != nil {
		t.Fatalf("carregar topologia: %v", err)
	}

	inv := NovoInventario()
	for _, espaco := range topo.Espacos {
		elem := mensagens.ElementoConfiguracao{
			Tipo:   mensagens.ElementoEspaco,
			ID:     espaco.EspacoID,
			Versao: 1,
			Dados:  funcMarshal(t, espaco),
		}
		if err := inv.Aplicar(elem); err != nil {
			t.Fatalf("aplicar espaço %s: %v", espaco.EspacoID, err)
		}
	}
	for _, fonte := range topo.Fontes {
		elem := mensagens.ElementoConfiguracao{
			Tipo:   mensagens.ElementoFonte,
			ID:     fonte.FonteID,
			Versao: 1,
			Dados:  funcMarshal(t, fonte),
		}
		if err := inv.Aplicar(elem); err != nil {
			t.Fatalf("aplicar fonte %s: %v", fonte.FonteID, err)
		}
	}

	cfg := ConfigValidacao{
		ToleranciaFuturo: 2 * time.Second,
		IdadeMaxima:      24 * time.Hour,
		Rel:              rel,
	}

	ttlDedup := 10 * time.Minute
	maxDedup := 200000
	janelaOrdenacao := 2 * time.Second

	cad := novaCadeia(entrada, 100, log, novoPublicador(produtor, reg, log),
		&Validador{Inventario: inv, Config: cfg, Reg: reg},
		&Pseudonimizador{Segredo: segredoTeste},
		NovoDeduplicador(ttlDedup, maxDedup, rel, reg, log),
		NovoOrdenador(janelaOrdenacao, rel, log),
	)

	return cad, rel
}

// funcMarshal serializa uma estrutura em JSON (auxiliar para testes).
func funcMarshal(t *testing.T, v any) []byte {
	dados, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return dados
}

// ptrMotivo devolve um ponteiro para um MotivoAnomalia.
func ptrMotivo(m mensagens.MotivoAnomalia) *mensagens.MotivoAnomalia {
	return &m
}

// TestTabela45 testa todos os casos da Tabela 4.5.
func TestTabela45(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	testes := []struct {
		nome            string
		ficheiro        string
		esperaEventos   int
		esperaAnomalias int
		esperaMotivo    *mensagens.MotivoAnomalia // nil se não há anomalia esperada
	}{
		{"valido", "01-valido.json", 1, 0, nil},
		{"campo-em-falta", "02-campo-em-falta.json", 0, 1, ptrMotivo(mensagens.MotivoCampoEmFalta)},
		{"tipo-invalido", "03-tipo-invalido.json", 0, 1, ptrMotivo(mensagens.MotivoValorInvalido)},
		{"json-truncado", "04-json-truncado.json", 0, 1, ptrMotivo(mensagens.MotivoJSONInvalido)},
		{"timestamp-futuro", "05-timestamp-futuro.json", 0, 1, ptrMotivo(mensagens.MotivoTimestampFuturo)},
		{"sensor-desconhecido", "06-sensor-desconhecido.json", 0, 1, ptrMotivo(mensagens.MotivoSensorDesconhecido)},
		{"espaco-incoerente", "07-espaco-incoerente.json", 0, 1, ptrMotivo(mensagens.MotivoEspacoIncoerente)},
		{"tipo-incompativel", "08-tipo-incompativel.json", 0, 1, ptrMotivo(mensagens.MotivoTipoIncompativel)},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			prod := &produtorFalso{}
			cad, rel := cadeiaRealFalsa(t, t0, prod)
			feita := cad.Executar(context.Background())

			// Ler evento do ficheiro.
			caminho := filepath.Join("testdata/tabela45", teste.ficheiro)
			bruto, err := os.ReadFile(caminho)
			if err != nil {
				t.Fatalf("ler %s: %v", teste.ficheiro, err)
			}

			// Enviar ao canal de entrada.
			cad.entrada <- Item{
				Bruto:      bruto,
				RecebidoEm: t0,
				Evento:     nil,
			}

			close(cad.entrada)
			rel.Avancar(5 * time.Second)

			select {
			case <-feita:
			case <-time.After(5 * time.Second):
				t.Fatal("cadeia não terminou a tempo")
			}

			// Contar eventos e anomalias.
			eventos, anomalias := 0, 0
			for _, pub := range prod.lista() {
				switch pub.topico {
				case mensagens.TopicoEventosValidados:
					eventos++
				case mensagens.TopicoAnomalias:
					anomalias++
				}
			}

			if eventos != teste.esperaEventos {
				t.Errorf("eventos: esperado %d, obtive %d", teste.esperaEventos, eventos)
			}
			if anomalias != teste.esperaAnomalias {
				t.Errorf("anomalias: esperado %d, obtive %d", teste.esperaAnomalias, anomalias)
			}
			if teste.esperaMotivo != nil && anomalias > 0 {
				pub := prod.lista()[0]
				anom, ok := pub.payload.(mensagens.Anomalia)
				if !ok {
					t.Fatal("payload não é Anomalia")
				}
				if anom.Motivo != *teste.esperaMotivo {
					t.Errorf("motivo: esperado %v, obtive %v", *teste.esperaMotivo, anom.Motivo)
				}
			}
		})
	}
}

// TestReordenacao testa reordenação e detecção de atrasados.
func TestReordenacao(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	prod := &produtorFalso{}
	cad, rel := cadeiaRealFalsa(t, t0, prod)

	feita := cad.Executar(context.Background())

	// Enviar 3 eventos fora de ordem: t=3, t=1, t=2.
	eventos := []struct {
		timestamp time.Time
		eventoID  string
	}{
		{t0.Add(3 * time.Second), "EVT-3"},
		{t0.Add(1 * time.Second), "EVT-1"},
		{t0.Add(2 * time.Second), "EVT-2"},
	}

	for _, ev := range eventos {
		bruto := []byte(fmt.Sprintf(
			`{"evento_id":"%s","fonte_id":"SENSOR-CAIS01","espaco_id":"CAIS01","viatura_id":null,"tipo_evento":"OCUPACAO","estado":"OCUPADO","timestamp":"%s"}`,
			ev.eventoID,
			ev.timestamp.Format(time.RFC3339),
		))
		cad.entrada <- Item{
			Bruto:      bruto,
			RecebidoEm: ev.timestamp,
			Evento:     nil,
		}
	}

	close(cad.entrada)
	// Avançar para libertar eventos.
	rel.Avancar(5 * time.Second)

	select {
	case <-feita:
	case <-time.After(5 * time.Second):
		t.Fatal("cadeia não terminou a tempo")
	}

	// Verificar que saem em ordem: 1, 2, 3.
	var saida []string
	for _, pub := range prod.lista() {
		if pub.topico == mensagens.TopicoEventosValidados {
			ev := pub.payload.(*mensagens.EventoValidado)
			saida = append(saida, ev.EventoID)
		}
	}

	if len(saida) != 3 {
		t.Fatalf("esperado 3 eventos, obtive %d", len(saida))
	}
	if saida[0] != "EVT-1" || saida[1] != "EVT-2" || saida[2] != "EVT-3" {
		t.Errorf("ordem de saída errada: %v", saida)
	}
}
