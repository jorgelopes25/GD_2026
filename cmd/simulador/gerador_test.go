package main

import (
	"bytes"
	"io"
	"log/slog"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	topologiaRef = "../../dados/topologia_referencia.json"
	cenarioDemo  = "../../cenarios/demo.json"
	escalaRef    = "../../dados/escala_exemplo.csv"
)

// logSilencioso é o logger dos testes: não polui a saída.
func logSilencioso() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// carregarReferencia lê a topologia e o cenário demo, validados entre si.
func carregarReferencia(t *testing.T) (dadosref.Topologia, dadosref.Cenario) {
	t.Helper()
	topo, err := dadosref.LerTopologia(topologiaRef)
	if err != nil {
		t.Fatal(err)
	}
	cen, err := dadosref.LerCenario(cenarioDemo)
	if err != nil {
		t.Fatal(err)
	}
	if err := dadosref.ValidarCenario(topo, cen); err != nil {
		t.Fatal(err)
	}
	return topo, cen
}

// planoCompleto gera o plano do cenário demo e aplica as falhas, com a semente indicada.
func planoCompleto(t *testing.T, semente uint64, escala []dadosref.LinhaEscala) *Plano {
	t.Helper()
	topo, cen := carregarReferencia(t)
	rng := rand.New(rand.NewPCG(semente, 0))
	p, err := gerarPlano(Entradas{Topologia: topo, Cenario: cen, Escala: escala, T0: inicioSemEspera, Log: logSilencioso()}, rng)
	if err != nil {
		t.Fatal(err)
	}
	aplicarFalhas(p, cen.Falhas, rng)
	return p
}

// corpos junta o instante de envio e o corpo de cada mensagem: é a "sequência de eventos" que se compara.
func corpos(p *Plano) []byte {
	var b bytes.Buffer
	for _, m := range p.Mensagens {
		b.WriteString(m.Envio.Format(time.RFC3339Nano))
		b.WriteByte(' ')
		b.Write(m.Corpo)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func TestMesmaSementeMesmaSequencia(t *testing.T) {
	a := corpos(planoCompleto(t, 42, nil))
	b := corpos(planoCompleto(t, 42, nil))
	if !bytes.Equal(a, b) {
		t.Fatal("duas gerações com a semente 42 devem ser iguais byte a byte")
	}
	c := corpos(planoCompleto(t, 43, nil))
	if bytes.Equal(a, c) {
		t.Fatal("a semente 43 devia gerar uma sequência diferente da 42")
	}
}

func TestDemoS010OcupaCAIS03AoMinutoUm(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	inicio := p.T0.Add(time.Minute)
	for _, m := range p.Mensagens {
		e := m.Evento
		if !m.Heartbeat && e.TipoEvento == mensagens.EventoOcupacao && e.EspacoID == "CAIS03" &&
			e.ViaturaID != nil && *e.ViaturaID == "V-S010" && e.Timestamp.Equal(inicio) {
			return
		}
	}
	t.Fatal("OCUPACAO de S010 no CAIS03 ao minuto 1 não encontrada")
}

func TestDemoLibertacaoDeS010SoAoMinutoCatorze(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	fim := p.T0.Add(14 * time.Minute)
	encontradas := 0
	for _, m := range p.Mensagens {
		e := m.Evento
		// Os heartbeats também mandam LIBERTACAO (LIVRE) quando o espaço está livre; só conta o evento do serviço.
		if m.Heartbeat || e.TipoEvento != mensagens.EventoLibertacao || e.EspacoID != "CAIS03" || e.ViaturaID == nil {
			continue
		}
		encontradas++
		if !e.Timestamp.Equal(fim) {
			t.Fatalf("LIBERTACAO do CAIS03 em %s; esperado só %s", e.Timestamp, fim)
		}
	}
	if encontradas == 0 {
		t.Fatal("nenhuma LIBERTACAO do serviço no CAIS03")
	}
}

func TestDemoSemEventosDoLUG007DepoisDoMinutoTres(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	corte := p.T0.Add(3 * time.Minute)
	for _, m := range p.Mensagens {
		if m.Evento.FonteID == "SENSOR-LUG007" && !m.Evento.Timestamp.Before(corte) {
			t.Fatalf("evento do SENSOR-LUG007 em %s, depois da falha", m.Evento.Timestamp)
		}
	}
}

// O evento do sensor desconhecido tem de chegar ao C1 à hora certa e intacto: se saísse adiantado, a anomalia seria
// TIMESTAMP_FUTURO e não SENSOR_DESCONHECIDO.
func TestDemoTemEventoDeSensorFantasma(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	encontrados := 0
	for _, m := range p.Mensagens {
		if m.Evento.FonteID != "SENSOR-FANTASMA" || temFalha(m, falhaDuplicado) {
			continue
		}
		encontrados++
		if !m.Envio.Equal(m.Evento.Timestamp) {
			t.Errorf("SENSOR-FANTASMA enviado em %s; esperado no instante do evento, %s", m.Envio, m.Evento.Timestamp)
		}
	}
	if encontrados != 1 {
		t.Fatalf("%d eventos do SENSOR-FANTASMA; esperado 1", encontrados)
	}
}

func TestEventosTemIDDeterministaPorFonte(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	vistos := map[string]bool{}
	for _, m := range p.Mensagens {
		if m.Falhas != nil && temFalha(m, falhaDuplicado) {
			continue // um duplicado repete o evento_id da original
		}
		if vistos[m.Evento.EventoID] {
			t.Fatalf("evento_id %s repetido", m.Evento.EventoID)
		}
		vistos[m.Evento.EventoID] = true
		if !strings.HasPrefix(m.Evento.EventoID, m.Evento.FonteID+"-") {
			t.Fatalf("evento_id %s não começa pela fonte %s", m.Evento.EventoID, m.Evento.FonteID)
		}
	}
}

func TestMundoNuncaDoisServicosNoMesmoEspaco(t *testing.T) {
	topo, cen := carregarReferencia(t)
	linhas, err := dadosref.LerEscalaCSV(escalaRef)
	if err != nil {
		t.Fatal(err)
	}
	if err := dadosref.ValidarEscala(topo, linhas); err != nil {
		t.Fatal(err)
	}
	// Com a escala de um dia e com o cenário demo, testa-se o modelo com muito mais serviços em jogo.
	for _, escala := range [][]dadosref.LinhaEscala{nil, linhas} {
		rng := rand.New(rand.NewPCG(7, 0))
		p, err := gerarPlano(Entradas{Topologia: topo, Cenario: cen, Escala: escala, T0: inicioSemEspera, Log: logSilencioso()}, rng)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range p.Mundo.IDsEspacos() {
			rs := p.Mundo.Reservas(id)
			for i := 1; i < len(rs); i++ {
				if rs[i].Inicio.Before(rs[i-1].Fim) {
					t.Fatalf("espaço %s com sobreposição: %v e %v", id, rs[i-1], rs[i])
				}
			}
		}
	}
}

func TestLivreUsaIntervalosMeioAbertos(t *testing.T) {
	topo, _ := carregarReferencia(t)
	m := NovoMundo(topo)
	t0 := inicioSemEspera
	m.Reservar("CAIS01", t0.Add(10*time.Minute), t0.Add(20*time.Minute), "V-X")
	casos := []struct {
		nome       string
		ini, fim   time.Duration
		esperLivre bool
	}{
		{"antes", 0, 10 * time.Minute, true},
		{"depois, a começar onde acaba", 20 * time.Minute, 30 * time.Minute, true},
		{"sobreposto no início", 5 * time.Minute, 15 * time.Minute, false},
		{"contido", 12 * time.Minute, 13 * time.Minute, false},
		{"intervalo vazio", 15 * time.Minute, 15 * time.Minute, false},
	}
	for _, c := range casos {
		if got := m.Livre("CAIS01", t0.Add(c.ini), t0.Add(c.fim)); got != c.esperLivre {
			t.Errorf("%s: Livre = %v; esperado %v", c.nome, got, c.esperLivre)
		}
	}
}

func TestEscolherRespeitaPreferidoOuPrimeiroLivre(t *testing.T) {
	topo, _ := carregarReferencia(t)
	m := NovoMundo(topo)
	t0 := inicioSemEspera
	ini, fim := t0.Add(time.Minute), t0.Add(10*time.Minute)

	if id, ok := m.Escolher("CAIS05", mensagens.ViaturaUrbano, 12, ini, fim); !ok || id != "CAIS05" {
		t.Fatalf("com o preferido livre devia escolher CAIS05, deu %q (%v)", id, ok)
	}
	m.Reservar("CAIS05", ini, fim, "V-A")
	id, ok := m.Escolher("CAIS05", mensagens.ViaturaUrbano, 12, ini, fim)
	if !ok || id == "CAIS05" {
		t.Fatalf("com o preferido ocupado não devia escolher CAIS05, deu %q (%v)", id, ok)
	}
	// Primeiro compatível por ordem de ID: CAIS01 aceita URBANO e cabe.
	if id != "CAIS01" {
		t.Fatalf("primeiro compatível livre devia ser CAIS01, deu %s", id)
	}
	if _, ok := m.Escolher("", mensagens.ViaturaArticulado, 17.5, ini, fim); !ok {
		t.Fatal("um articulado devia encontrar um lugar de 19 m")
	}
	if id, _ := m.Escolher("", mensagens.ViaturaArticulado, 17.5, ini, fim); id == "CAIS01" {
		t.Fatal("um articulado não cabe em CAIS01 (15 m)")
	}
}

// planoSintetico monta um plano pequeno à mão, com um só cais URBANO, para testar a espera de serviços.
func planoSintetico(t *testing.T, comprimentoMax float64) *Plano {
	t.Helper()
	cmax := comprimentoMax
	topo := dadosref.Topologia{Espacos: []mensagens.Espaco{{
		EspacoID: "CAIS01", Tipo: mensagens.EspacoCais, Designacao: "Cais 1", Zona: "NORTE", Capacidade: 1,
		ComprimentoMaxM: &cmax, TiposViatura: []mensagens.TipoViatura{mensagens.ViaturaUrbano},
		EstadoOperacional: mensagens.OperacionalAtivo,
	}}}
	p := &Plano{T0: inicioSemEspera, Fim: inicioSemEspera.Add(time.Hour), Mundo: NovoMundo(topo), Falhas: map[string]int{},
		fonteDeEsp: map[string]mensagens.Fonte{
			"CAIS01":      {FonteID: "SENSOR-CAIS01", TipoFonte: mensagens.FonteSensorVaga, EspacoID: "CAIS01", Ativa: true},
			acessoEntrada: {FonteID: "CANCELA-N", TipoFonte: mensagens.FonteCancela, EspacoID: acessoEntrada, Ativa: true},
			acessoSaida:   {FonteID: "CANCELA-S", TipoFonte: mensagens.FonteCancela, EspacoID: acessoSaida, Ativa: true},
		}}
	return p
}

func TestServicoEsperaAteLibertarOEspaco(t *testing.T) {
	p := planoSintetico(t, 15)
	t0 := p.T0
	p.agendarServico(ServicoAgendado{ServicoID: "S1", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		EspacoPreferido: "CAIS01", ChegadaPrevista: t0.Add(time.Minute), PartidaPrevista: t0.Add(10 * time.Minute)}, logSilencioso())
	p.agendarServico(ServicoAgendado{ServicoID: "S2", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		EspacoPreferido: "CAIS01", ChegadaPrevista: t0.Add(2 * time.Minute), PartidaPrevista: t0.Add(11 * time.Minute)}, logSilencioso())

	rs := p.Mundo.Reservas("CAIS01")
	if len(rs) != 2 {
		t.Fatalf("reservas = %d; esperado 2", len(rs))
	}
	if !rs[1].Inicio.Equal(t0.Add(10 * time.Minute)) {
		t.Fatalf("S2 devia ocupar o cais quando S1 sai, às 10 min; ocupou às %s", rs[1].Inicio.Sub(t0))
	}
	if len(p.SemEspaco) != 0 {
		t.Fatalf("nenhum serviço devia ficar sem espaço: %v", p.SemEspaco)
	}
}

func TestServicoSemEspacoAteAPartidaFicaRegistado(t *testing.T) {
	p := planoSintetico(t, 15)
	t0 := p.T0
	p.agendarServico(ServicoAgendado{ServicoID: "S1", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		EspacoPreferido: "CAIS01", ChegadaPrevista: t0.Add(time.Minute), PartidaPrevista: t0.Add(30 * time.Minute)}, logSilencioso())
	p.agendarServico(ServicoAgendado{ServicoID: "S2", TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12,
		EspacoPreferido: "CAIS01", ChegadaPrevista: t0.Add(2 * time.Minute), PartidaPrevista: t0.Add(5 * time.Minute)}, logSilencioso())
	if len(p.SemEspaco) != 1 || p.SemEspaco[0] != "S2" {
		t.Fatalf("SemEspaco = %v; esperado [S2]", p.SemEspaco)
	}
	// S2 continua a ter ENTRADA e SAIDA, mesmo sem espaço.
	entradas, saidas := 0, 0
	for _, m := range p.Mensagens {
		if m.Evento.ViaturaID != nil && *m.Evento.ViaturaID == "V-S2" {
			switch m.Evento.TipoEvento {
			case mensagens.EventoEntrada:
				entradas++
			case mensagens.EventoSaida:
				saidas++
			}
		}
	}
	if entradas != 1 || saidas != 1 {
		t.Fatalf("S2: entradas=%d saidas=%d; esperado 1 e 1", entradas, saidas)
	}
}

// No cenário demo o S011 encontra o CAIS03 ocupado pelo S010 atrasado e vai para o CAIS04, o cais que o C4 propõe:
// o CAIS01 está livre mas planeado para o S029, o CAIS02 ocupado pelo S021.
func TestDemoS011VaiParaOCais04(t *testing.T) {
	topo, _ := carregarReferencia(t)
	m := NovoMundo(topo)
	t0 := inicioSemEspera
	m.Reservar("CAIS03", t0.Add(time.Minute), t0.Add(14*time.Minute), "V-S010")
	m.Reservar("CAIS02", t0.Add(3*time.Minute), t0.Add(9*time.Minute), "V-S021")
	planeados := []Planeado{{ServicoID: "S029", EspacoID: "CAIS01", Inicio: t0.Add(12 * time.Minute), Fim: t0.Add(15 * time.Minute)}}
	id, ok := m.EscolherAlternativa("CAIS03", "S011", mensagens.ViaturaUrbano, 12, t0.Add(8*time.Minute), t0.Add(12*time.Minute), planeados)
	if !ok || id != "CAIS04" {
		t.Fatalf("S011 devia ir para o CAIS04, deu %q (%v)", id, ok)
	}
	m.Reservar("CAIS04", t0, t0.Add(time.Hour), "")
	if id, ok := m.EscolherAlternativa("CAIS03", "S011", mensagens.ViaturaUrbano, 12, t0.Add(8*time.Minute), t0.Add(12*time.Minute), planeados); ok {
		t.Fatalf("sem equivalente livre e não planeado devia falhar, deu %q", id)
	}
}

// O plano completo do cenário demo põe a viatura do S011 no CAIS04 e nenhuma outra viatura no CAIS01 do S029.
func TestPlanoDemoS011NoCais04(t *testing.T) {
	p := planoCompleto(t, 42, nil)
	onde := map[string]string{}
	for _, m := range p.Mensagens {
		ev := m.Evento
		if ev.TipoEvento == mensagens.EventoOcupacao && ev.ViaturaID != nil && !m.Heartbeat {
			onde[*ev.ViaturaID] = ev.EspacoID
		}
	}
	if onde["V-S011"] != "CAIS04" || onde["V-S010"] != "CAIS03" || onde["V-S029"] != "CAIS01" {
		t.Fatalf("S010 → %s, S011 → %s, S029 → %s", onde["V-S010"], onde["V-S011"], onde["V-S029"])
	}
}
