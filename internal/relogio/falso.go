package relogio

import (
	"sort"
	"sync"
	"time"
)

// capacidadeTicks é o tamanho do buffer de cada ticker falso. Um ticker lento perde ticks,
// como o ticker real; com 100 ticks, um teste que avança o tempo de uma vez não perde nenhum.
const capacidadeTicks = 100

// Falso é um relógio controlado pelo teste. O tempo só avança com Avancar.
type Falso struct {
	mu      sync.Mutex
	agora   time.Time
	tickers []*tickerFalso
	apos    []*aposFalso
}

// NovoFalso cria um relógio falso que começa em inicio (convertido para UTC).
func NovoFalso(inicio time.Time) *Falso {
	return &Falso{agora: inicio.UTC()}
}

// Agora devolve o instante atual do relógio falso.
func (f *Falso) Agora() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.agora
}

// NovoTicker cria um ticker que dispara a cada d de tempo falso.
func (f *Falso) NovoTicker(d time.Duration) Ticker {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &tickerFalso{c: make(chan time.Time, capacidadeTicks), periodo: d, proximo: f.agora.Add(d)}
	f.tickers = append(f.tickers, t)
	return t
}

// Apos devolve um canal que recebe um valor quando passam d de tempo falso.
func (f *Falso) Apos(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := &aposFalso{c: make(chan time.Time, 1), quando: f.agora.Add(d)}
	f.apos = append(f.apos, a)
	return a.c
}

// Avancar avança o tempo em d, disparando, por ordem, os tickers e os Apos que vencem nesse intervalo.
// Cada disparo tem o instante em que deveria ocorrer.
func (f *Falso) Avancar(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fim := f.agora.Add(d)
	for {
		instante, proximo := f.proximoEvento(fim)
		if proximo == nil {
			break
		}
		f.agora = instante
		proximo()
	}
	f.agora = fim
}

// proximoEvento devolve o instante e a ação mais cedo até fim, ou nil se não houver nenhum.
// Chamado com o mutex bloqueado.
func (f *Falso) proximoEvento(fim time.Time) (time.Time, func()) {
	type evento struct {
		quando time.Time
		fazer  func()
	}
	var eventos []evento
	for _, t := range f.tickers {
		if !t.parado && !t.proximo.After(fim) {
			t := t
			eventos = append(eventos, evento{t.proximo, func() {
				select {
				case t.c <- t.proximo:
				default:
				}
				t.proximo = t.proximo.Add(t.periodo)
			}})
		}
	}
	for _, a := range f.apos {
		if !a.disparado && !a.quando.After(fim) {
			a := a
			eventos = append(eventos, evento{a.quando, func() {
				a.disparado = true
				a.c <- a.quando
			}})
		}
	}
	if len(eventos) == 0 {
		return time.Time{}, nil
	}
	sort.SliceStable(eventos, func(i, j int) bool { return eventos[i].quando.Before(eventos[j].quando) })
	return eventos[0].quando, eventos[0].fazer
}

type tickerFalso struct {
	c       chan time.Time
	periodo time.Duration
	proximo time.Time
	parado  bool
}

func (t *tickerFalso) C() <-chan time.Time { return t.c }

// Parar deixa de disparar o ticker. Não fecha o canal, como o ticker real.
func (t *tickerFalso) Parar() { t.parado = true }

type aposFalso struct {
	c         chan time.Time
	quando    time.Time
	disparado bool
}
