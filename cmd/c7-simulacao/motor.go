package main

import (
	"container/heap"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	esperaMaxima   = 30 * time.Minute // depois disto, a viatura conta como não servida
	periodoEspera  = time.Minute      // de quanto em quanto tempo a fila tenta outra vez
	ocupacaoSemFim = 10 * time.Minute // quanto fica quem já ocupa um cais sem escala que o explique
	lambdaPorTroco = 30.0             // a Poisson soma-se por troços: exp(-λ) dá zero com λ grande
)

// Métricas de um cenário (os nomes do contrato ResultadoSimulacao.metricas).
const (
	metServidos      = "servidos"
	metNaoServidos   = "nao_servidos"
	metPctPreferido  = "pct_no_preferido"
	metEsperaMedia   = "espera_media_min"
	metEsperaMaxima  = "espera_max_min"
	metOcupacaoMax   = "ocupacao_max_pct"
	metOcupacaoMedia = "ocupacao_media_pct"
	metConflitos     = "conflitos"
)

type tipoEvento int

const (
	evPartida tipoEvento = iota
	evChegada
	evTentarFila
)

// evento do motor. A ordem é (instante, sequência), por isso dois eventos no mesmo instante têm sempre a mesma ordem.
type evento struct {
	quando time.Time
	seq    int
	tipo   tipoEvento
	cais   string // evPartida
	viagem int    // evChegada: índice em motor.viagens
}

type filaEventos []evento

func (f filaEventos) Len() int { return len(f) }
func (f filaEventos) Less(i, j int) bool {
	if !f[i].quando.Equal(f[j].quando) {
		return f[i].quando.Before(f[j].quando)
	}
	return f[i].seq < f[j].seq
}
func (f filaEventos) Swap(i, j int) { f[i], f[j] = f[j], f[i] }
func (f *filaEventos) Push(x any)   { *f = append(*f, x.(evento)) }
func (f *filaEventos) Pop() any {
	n := len(*f) - 1
	e := (*f)[n]
	*f = (*f)[:n]
	return e
}

// viagem é uma chegada a simular: da escala ou extra.
type viagem struct {
	pedido      alocacao.Pedido // Inicio = chegada; Fim = chegada + permanência
	permanencia time.Duration
	atraso      time.Duration // atraso da partida, sorteado antes de a simulação começar
}

// motor é uma simulação de eventos discretos (O4.2.1.c) com relógio virtual.
type motor struct {
	agora   time.Time
	inicio  time.Time
	fim     time.Time // fim da janela medida; a fila e os cais continuam até esvaziar
	eventos filaEventos
	seq     int

	espacos     []alocacao.Espaco // só cais, por ID, com os fechados do cenário
	disponiveis int               // cais ATIVOS
	ocup        map[string]bool
	reservas    []alocacao.Reserva // quem está no cais e até quando estava previsto
	viagens     []viagem
	espera      []int // índices em viagens, por ordem de chegada
	tique       bool  // há um evTentarFila marcado

	servidos, naoServidos, comPreferido, noPreferido, conflitos int
	esperaTotal, esperaMax                                      time.Duration
	ocupadoTempo                                                time.Duration // soma de (cais ocupados × tempo)
	ocupadosMax                                                 int
}

// Simular corre o cenário e devolve as métricas. É uma função pura: a mesma fotografia, os mesmos parâmetros e a
// mesma semente dão sempre o mesmo resultado (RNF11). A semente é a única fonte de aleatoriedade.
//
// Os sorteios fazem-se todos antes de a simulação começar, sempre pela mesma ordem e em igual número. Dois
// cenários que só diferem nos cais fechados têm por isso as mesmas chegadas e os mesmos atrasos, e a diferença
// entre eles vem só dos cais.
func Simular(f Fotografia, p Parametros, semente int64) map[string]float64 {
	sorte := rand.New(rand.NewPCG(uint64(semente), 0))
	m := &motor{agora: f.Instante, inicio: f.Instante, fim: f.Instante.Add(time.Duration(p.Duracao)), ocup: map[string]bool{}}
	m.prepararCais(f, p, sorte)
	m.prepararChegadas(f, p, sorte)
	for m.eventos.Len() > 0 {
		e := heap.Pop(&m.eventos).(evento)
		m.avancar(e.quando)
		switch e.tipo {
		case evPartida:
			delete(m.ocup, e.cais)
			m.reservas = slices.DeleteFunc(m.reservas, func(r alocacao.Reserva) bool { return r.EspacoID == e.cais })
		case evChegada:
			m.chegar(e.viagem)
		case evTentarFila:
			m.tique = false
			m.tentarFila()
		}
	}
	return m.metricas()
}

func (m *motor) marcar(e evento) {
	e.seq = m.seq
	m.seq++
	heap.Push(&m.eventos, e)
}

// avancar move o relógio virtual e soma a ocupação do intervalo, só dentro da janela medida.
func (m *motor) avancar(para time.Time) {
	ate := para
	if ate.After(m.fim) {
		ate = m.fim
	}
	if ate.After(m.agora) {
		m.ocupadoTempo += time.Duration(len(m.ocup)) * ate.Sub(m.agora)
	}
	if para.After(m.agora) {
		m.agora = para
	}
}

// prepararCais aplica os cais fechados e o estado inicial. Quem já lá está sai à hora da escala que o explica (o
// serviço com esse cais como preferido que já devia ter chegado) ou, sem escala, ao fim de ocupacaoSemFim.
func (m *motor) prepararCais(f Fotografia, p Parametros, sorte *rand.Rand) {
	for _, e := range f.Espacos {
		if e.Tipo != mensagens.EspacoCais {
			continue
		}
		cais := alocacao.EspacoDe(e)
		ocupado := f.Estados[e.EspacoID] == mensagens.EspacoOcupado
		var atraso time.Duration
		if ocupado { // sorteado mesmo que o cais feche, para não mudar os sorteios seguintes
			atraso = sortearAtraso(p, sorte)
		}
		if slices.Contains(p.EspacosFechados, e.EspacoID) {
			cais.Operacional = mensagens.OperacionalFechado
		}
		m.espacos = append(m.espacos, cais)
		if cais.Operacional != mensagens.OperacionalAtivo {
			continue
		}
		m.disponiveis++
		if !ocupado {
			continue
		}
		m.ocup[e.EspacoID] = true
		saida := f.Instante.Add(ocupacaoSemFim)
		for _, s := range f.Escalas { // por chegada: fica a mais recente
			if s.EspacoPreferido != nil && *s.EspacoPreferido == e.EspacoID && !s.ChegadaPrevista.After(f.Instante) && s.PartidaPrevista.After(f.Instante) {
				saida = s.PartidaPrevista
				m.reservar(e.EspacoID, s.ServicoID, s.ChegadaPrevista, s.PartidaPrevista)
			}
		}
		m.marcar(evento{quando: saida.Add(atraso), tipo: evPartida, cais: e.EspacoID})
	}
	m.ocupadosMax = len(m.ocup)
}

func (m *motor) reservar(cais, servico string, inicio, fim time.Time) {
	m.reservas = slices.DeleteFunc(m.reservas, func(r alocacao.Reserva) bool { return r.EspacoID == cais })
	m.reservas = append(m.reservas, alocacao.Reserva{AtribuicaoID: servico, EspacoID: cais, ServicoID: servico,
		Inicio: inicio, Fim: fim, Estado: mensagens.AtribuicaoEmCurso})
}

// prepararChegadas junta as chegadas da escala dentro da janela e, com multiplicador M > 1, chegadas extra: em cada
// hora, um número de Poisson com média (M-1) × chegadas da escala nessa hora, em instantes uniformes, cada uma
// copiada de um serviço dessa hora. Com M < 1, cada chegada da escala fica com probabilidade M.
func (m *motor) prepararChegadas(f Fotografia, p Parametros, sorte *rand.Rand) {
	var base []mensagens.Escala
	for _, s := range f.Escalas {
		if s.ChegadaPrevista.After(f.Instante) && s.ChegadaPrevista.Before(m.fim) {
			base = append(base, s)
		}
	}
	chegadas := base
	switch mult := p.MultiplicadorChegadas; {
	case mult < 1:
		chegadas = nil
		for _, s := range base {
			if sorte.Float64() < mult {
				chegadas = append(chegadas, s)
			}
		}
	case mult > 1:
		chegadas = slices.Clone(base)
		n := 0
		for de := f.Instante; de.Before(m.fim); de = de.Add(time.Hour) {
			ate := de.Add(time.Hour)
			if ate.After(m.fim) {
				ate = m.fim
			}
			var daHora []mensagens.Escala
			for _, s := range base {
				if !s.ChegadaPrevista.Before(de) && s.ChegadaPrevista.Before(ate) {
					daHora = append(daHora, s)
				}
			}
			for range poisson((mult-1)*float64(len(daHora)), sorte) {
				modelo := daHora[sorte.IntN(len(daHora))]
				n++
				chegada := de.Add(time.Duration(sorte.Int64N(int64(ate.Sub(de))))).Truncate(time.Millisecond)
				extra := modelo
				extra.ServicoID = fmt.Sprintf("EXTRA-%05d", n)
				extra.ChegadaPrevista, extra.PartidaPrevista = chegada, chegada.Add(modelo.PartidaPrevista.Sub(modelo.ChegadaPrevista))
				chegadas = append(chegadas, extra)
			}
		}
		ordenarEscalas(chegadas)
	}
	for i, s := range chegadas {
		v := viagem{pedido: alocacao.PedidoDe(s), permanencia: s.PartidaPrevista.Sub(s.ChegadaPrevista), atraso: sortearAtraso(p, sorte)}
		if v.permanencia <= 0 { // a ordem é verificada no C1; aqui só se evita uma partida no passado
			v.permanencia = time.Minute
		}
		m.viagens = append(m.viagens, v)
		m.marcar(evento{quando: s.ChegadaPrevista, tipo: evChegada, viagem: i})
	}
}

// sortearAtraso usa sempre dois sorteios, haja ou não atraso, para a sequência não depender dos parâmetros.
func sortearAtraso(p Parametros, sorte *rand.Rand) time.Duration {
	u, x := sorte.Float64(), sorte.ExpFloat64()
	if u >= p.AtrasoPartidaProb {
		return 0
	}
	return time.Duration(x * float64(p.AtrasoPartidaMedio)).Truncate(time.Millisecond)
}

// poisson sorteia um número de Poisson pelo método de Knuth, em troços de λ para exp(-λ) não chegar a zero.
func poisson(lambda float64, sorte *rand.Rand) int {
	n := 0
	for lambda > 0 {
		l := min(lambda, lambdaPorTroco)
		lambda -= l
		limite, produto := math.Exp(-l), sorte.Float64()
		for produto > limite {
			n++
			produto *= sorte.Float64()
		}
	}
	return n
}

// chegar conta o conflito, se houver, e põe a viatura na fila. Quem já esperava tenta primeiro.
func (m *motor) chegar(i int) {
	p := m.viagens[i].pedido
	if m.emConflito(p) {
		m.conflitos++
	}
	m.espera = append(m.espera, i)
	m.tentarFila()
}

// emConflito usa a regra do C4 (alocacao.DetetarConflitos): o cais preferido está ocupado por uma viatura que já
// devia ter saído, ou sem escala que a explique.
func (m *motor) emConflito(p alocacao.Pedido) bool {
	if p.Preferido == "" {
		return false
	}
	com := append(slices.Clone(m.reservas), alocacao.Reserva{AtribuicaoID: p.ServicoID, EspacoID: p.Preferido, ServicoID: p.ServicoID,
		Inicio: m.agora, Fim: m.agora.Add(p.Fim.Sub(p.Inicio)), Estado: mensagens.AtribuicaoAtiva})
	return len(alocacao.DetetarConflitos(m.agora, 0, com, m.ocup)) > 0
}

// tentarFila tenta dar cais a cada viatura à espera, por ordem de chegada, com as regras do C4 (alocacao.Escolher).
// Quem passou de esperaMaxima desiste. Se ficar alguém, volta a tentar daqui a um minuto.
func (m *motor) tentarFila() {
	var ficam []int
	for _, i := range m.espera {
		v := m.viagens[i]
		esperou := m.agora.Sub(v.pedido.Inicio)
		if esperou <= esperaMaxima && m.servir(v, esperou) {
			continue
		}
		if esperou >= esperaMaxima {
			m.naoServidos++
			continue
		}
		ficam = append(ficam, i)
	}
	m.espera = ficam
	if len(ficam) > 0 && !m.tique {
		m.tique = true
		m.marcar(evento{quando: m.agora.Add(periodoEspera), tipo: evTentarFila})
	}
}

func (m *motor) servir(v viagem, esperou time.Duration) bool {
	p := v.pedido
	p.Inicio, p.Fim = m.agora, m.agora.Add(v.permanencia)
	cais, ok := alocacao.Escolher(p, m.espacos, m.reservas, m.ocup, m.agora, nil)
	if !ok {
		return false
	}
	m.reservar(cais, p.ServicoID, p.Inicio, p.Fim)
	m.ocup[cais] = true
	if m.agora.Before(m.fim) {
		m.ocupadosMax = max(m.ocupadosMax, len(m.ocup))
	}
	m.marcar(evento{quando: p.Fim.Add(v.atraso), tipo: evPartida, cais: cais})
	m.servidos++
	m.esperaTotal += esperou
	m.esperaMax = max(m.esperaMax, esperou)
	if p.Preferido != "" {
		m.comPreferido++
		if p.Preferido == cais {
			m.noPreferido++
		}
	}
	return true
}

func (m *motor) metricas() map[string]float64 {
	divisao := func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return a / b
	}

	janela := m.fim.Sub(m.inicio)
	return map[string]float64{
		metServidos:      float64(m.servidos),
		metNaoServidos:   float64(m.naoServidos),
		metPctPreferido:  arredondar2(100 * divisao(float64(m.noPreferido), float64(m.comPreferido))),
		metEsperaMedia:   arredondar2(divisao(m.esperaTotal.Minutes(), float64(m.servidos))),
		metEsperaMaxima:  arredondar2(m.esperaMax.Minutes()),
		metOcupacaoMax:   arredondar2(100 * divisao(float64(m.ocupadosMax), float64(m.disponiveis))),
		metOcupacaoMedia: arredondar2(100 * divisao(m.ocupadoTempo.Seconds(), janela.Seconds()*float64(m.disponiveis))),
		metConflitos:     float64(m.conflitos),
	}
}
