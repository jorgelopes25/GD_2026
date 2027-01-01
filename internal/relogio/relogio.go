// Package relogio dá a todo o código que depende do tempo um relógio injetável.
// Os testes usam Falso, que só avança quando lhe pedem.
package relogio

import "time"

// Relogio é a fonte de tempo. Agora devolve sempre UTC.
type Relogio interface {
	Agora() time.Time
	NovoTicker(d time.Duration) Ticker
	Apos(d time.Duration) <-chan time.Time
}

// Ticker dispara periodicamente através de C.
type Ticker interface {
	C() <-chan time.Time
	Parar()
}

// realRelogio usa o relógio do sistema.
type realRelogio struct{}

// Real devolve o relógio do sistema.
func Real() Relogio { return realRelogio{} }

func (realRelogio) Agora() time.Time { return time.Now().UTC() }

func (realRelogio) NovoTicker(d time.Duration) Ticker {
	return &tickerReal{t: time.NewTicker(d)}
}

func (realRelogio) Apos(d time.Duration) <-chan time.Time { return time.After(d) }

type tickerReal struct{ t *time.Ticker }

func (t *tickerReal) C() <-chan time.Time { return t.t.C }
func (t *tickerReal) Parar()              { t.t.Stop() }
