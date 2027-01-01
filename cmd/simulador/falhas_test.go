package main

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// falhasSo cria um cenário de falhas com só uma percentagem, para isolar cada tipo.
func falhasSo(f func(*dadosref.Falhas)) dadosref.Falhas {
	var x dadosref.Falhas
	f(&x)
	return x
}

// planoSemFalhas gera o plano do demo sem aplicar falhas, para que os testes apliquem só o que querem.
func planoSemFalhas(t *testing.T) *Plano {
	t.Helper()
	topo, cen := carregarReferencia(t)
	p, err := gerarPlano(Entradas{Topologia: topo, Cenario: cen, T0: inicioSemEspera, Log: logSilencioso()}, rand.New(rand.NewPCG(42, 0)))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// valido diz se o corpo é um evento válido, com as regras de forma (as de tempo são do C1).
func valido(corpo []byte) (mensagens.EventoFisico, error) {
	var e mensagens.EventoFisico
	if err := json.Unmarshal(corpo, &e); err != nil {
		return e, err
	}
	return e, e.Validar()
}

func TestAsQuatroVariantesInvalidasFalhamComoDeve(t *testing.T) {
	p := planoSemFalhas(t)
	base := p.Mensagens[0]

	// 0: campo em falta.
	m := base
	corromper(&m, 0)
	if _, err := valido(m.Corpo); err == nil {
		t.Error("variante 0 (campo em falta) devia falhar a validação")
	}
	// 1: tipo_evento inválido.
	m = base
	corromper(&m, 1)
	if _, err := valido(m.Corpo); err == nil {
		t.Error("variante 1 (tipo inválido) devia falhar a validação")
	}
	// 2: timestamp 1 h no futuro (passa a forma; o C1 é que o recusa pela regra de tempo).
	m = base
	corromper(&m, 2)
	e, err := valido(m.Corpo)
	if err != nil {
		t.Errorf("variante 2 (timestamp futuro) devia passar a forma: %v", err)
	}
	if d := e.Timestamp.Sub(base.Evento.Timestamp); d != time.Hour {
		t.Errorf("variante 2: deslocamento de %s; esperado 1 h", d)
	}
	// 3: JSON truncado.
	m = base
	corromper(&m, 3)
	if json.Valid(m.Corpo) {
		t.Error("variante 3 (JSON truncado) devia ser JSON inválido")
	}
}

func TestInvalidosRodamPelasQuatroVariantes(t *testing.T) {
	p := planoSemFalhas(t)
	aplicarFalhas(p, falhasSo(func(f *dadosref.Falhas) { f.InvalidosPct = 100 }), rand.New(rand.NewPCG(1, 0)))

	// Com 100 %, cada mensagem é corrompida pela ordem de envio; as primeiras quatro cobrem as quatro variantes.
	// O plano já vem ordenado por instante, e aplicarFalhas corrompe pela mesma ordem.
	if json.Valid(p.Mensagens[3].Corpo) {
		t.Fatal("a 4.ª mensagem devia ter o JSON truncado")
	}
	if _, err := valido(p.Mensagens[0].Corpo); err == nil {
		t.Fatal("a 1.ª mensagem devia ser a variante sem fonte_id")
	}
	// Todas menos a do sensor desconhecido, que tem de chegar intacta.
	if esperado := len(p.Mensagens) - p.Falhas[falhaSensorDesconhecido]; p.Falhas["invalido"] != esperado {
		t.Fatalf("falhas inválidas = %d; esperado %d", p.Falhas["invalido"], esperado)
	}
}

func TestSensorDesconhecidoNaoLevaOutrasFalhas(t *testing.T) {
	p := planoSemFalhas(t)
	aplicarFalhas(p, falhasSo(func(f *dadosref.Falhas) { f.ForaDeOrdemPct, f.InvalidosPct = 100, 100 }), rand.New(rand.NewPCG(1, 0)))

	encontrados := 0
	for _, m := range p.Mensagens {
		if !temFalha(m, falhaSensorDesconhecido) {
			continue
		}
		encontrados++
		if !m.Envio.Equal(m.Evento.Timestamp) {
			t.Errorf("%s enviado em %s; esperado %s", m.Evento.FonteID, m.Envio, m.Evento.Timestamp)
		}
		if _, err := valido(m.Corpo); err != nil {
			t.Errorf("%s foi corrompido: %v", m.Evento.FonteID, err)
		}
	}
	if encontrados == 0 {
		t.Fatal("o plano do demo devia ter um sensor desconhecido")
	}
}

func TestDuplicadosRepetemOEventoID(t *testing.T) {
	p := planoSemFalhas(t)
	originais := len(p.Mensagens)
	aplicarFalhas(p, falhasSo(func(f *dadosref.Falhas) { f.DuplicadosPct = 100 }), rand.New(rand.NewPCG(1, 0)))

	if len(p.Mensagens) != 2*originais {
		t.Fatalf("com 100 %% de duplicados esperava-se o dobro: %d de %d", len(p.Mensagens), originais)
	}
	porID := map[string]int{}
	for _, m := range p.Mensagens {
		porID[m.Evento.EventoID]++
	}
	for id, n := range porID {
		if n != 2 {
			t.Fatalf("evento_id %s aparece %d vezes; esperado 2 (original e duplicado)", id, n)
		}
	}
}

func TestForaDeOrdemTrocaOsInstantesDeEnvio(t *testing.T) {
	p := planoSemFalhas(t)
	aplicarFalhas(p, falhasSo(func(f *dadosref.Falhas) { f.ForaDeOrdemPct = 100 }), rand.New(rand.NewPCG(1, 0)))

	trocados, atrasados := 0, 0
	for _, m := range p.Mensagens {
		if m.Envio.Equal(m.Evento.Timestamp) {
			continue
		}
		trocados++
		if m.Envio.Sub(m.Evento.Timestamp) > 3*time.Second {
			atrasados++
		}
	}
	if trocados == 0 {
		t.Fatal("com 100 % de fora de ordem devia haver envios trocados")
	}
	if atrasados == 0 {
		t.Fatal("devia haver pelo menos um envio com atraso superior a 3 s")
	}
	// A lista final sai ordenada por instante de envio.
	for i := 1; i < len(p.Mensagens); i++ {
		if p.Mensagens[i].Envio.Before(p.Mensagens[i-1].Envio) {
			t.Fatal("as mensagens não estão ordenadas por instante de envio")
		}
	}
}

func TestFalhaDeFonteCortaTudoDepoisDoInstante(t *testing.T) {
	p := planoSemFalhas(t)
	corte := p.T0.Add(3 * time.Minute)
	aplicarFalhas(p, falhasSo(func(f *dadosref.Falhas) {
		f.FalhaFonte = []dadosref.FalhaFonte{{FonteID: "SENSOR-LUG007", Desde: dadosref.Duracao(3 * time.Minute)}}
	}), rand.New(rand.NewPCG(1, 0)))

	if p.Falhas["falha_fonte"] == 0 {
		t.Fatal("a falha de fonte devia ter removido eventos (heartbeats inclusive)")
	}
	for _, m := range p.Mensagens {
		if m.Evento.FonteID == "SENSOR-LUG007" && !m.Evento.Timestamp.Before(corte) {
			t.Fatalf("SENSOR-LUG007 ainda envia em %s", m.Evento.Timestamp)
		}
	}
}

func TestSemFalhasOPlanoFicaIgual(t *testing.T) {
	a := planoSemFalhas(t)
	b := planoSemFalhas(t)
	aplicarFalhas(b, dadosref.Falhas{}, rand.New(rand.NewPCG(1, 0)))
	if len(a.Mensagens) != len(b.Mensagens) {
		t.Fatalf("sem falhas o número de mensagens não devia mudar: %d e %d", len(a.Mensagens), len(b.Mensagens))
	}
	for i := range a.Mensagens {
		if string(a.Mensagens[i].Corpo) != string(b.Mensagens[i].Corpo) {
			t.Fatalf("mensagem %d mudou sem falhas", i)
		}
	}
	// O sensor desconhecido vem do próprio cenário (não é uma falha injetada), por isso é o único que pode aparecer.
	for tipo := range b.Falhas {
		if tipo != falhaSensorDesconhecido {
			t.Fatalf("sem falhas injetadas não devia haver contagem de %q: %v", tipo, b.Falhas)
		}
	}
}
