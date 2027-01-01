// Package metricas guarda contadores e latências dos serviços, para o endpoint /metricas.
package metricas

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// maxAmostras é o número de amostras guardadas por latência; as mais antigas saem primeiro.
const maxAmostras = 10000

// Registo agrupa os contadores e as latências de um serviço. É seguro para concorrência.
type Registo struct {
	mu         sync.Mutex
	contadores map[string]*Contador
	latencias  map[string]*Latencia
	valores    map[string]func() int64
}

// Novo cria um registo vazio.
func Novo() *Registo {
	return &Registo{contadores: map[string]*Contador{}, latencias: map[string]*Latencia{}, valores: map[string]func() int64{}}
}

// Contador devolve o contador com esse nome, criando-o se não existir.
func (r *Registo) Contador(nome string) *Contador {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.contadores[nome]
	if !ok {
		c = &Contador{}
		r.contadores[nome] = c
	}
	return c
}

// Latencia devolve a latência com esse nome, criando-a se não existir.
func (r *Registo) Latencia(nome string) *Latencia {
	r.mu.Lock()
	defer r.mu.Unlock()
	l, ok := r.latencias[nome]
	if !ok {
		l = &Latencia{}
		r.latencias[nome] = l
	}
	return l
}

// Valor regista um valor que sobe e desce (ex. clientes ligados), lido por f a cada Instantaneo. f tem de ser
// segura para concorrência. Registar outra vez com o mesmo nome substitui a função.
func (r *Registo) Valor(nome string, f func() int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.valores[nome] = f
}

// Instantaneo devolve os contadores e, para cada latência, n, p50, p95, p99 e máximo em milissegundos.
func (r *Registo) Instantaneo() map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]any, len(r.contadores)+len(r.latencias))
	for nome, c := range r.contadores {
		out[nome] = c.Valor()
	}
	for nome, l := range r.latencias {
		out[nome] = l.resumo()
	}
	for nome, f := range r.valores {
		out[nome] = f()
	}
	return out
}

// Contador é um inteiro de 64 bits que só cresce (usa operações atómicas).
type Contador struct {
	valor atomic.Int64
}

// Inc soma 1.
func (c *Contador) Inc() { c.valor.Add(1) }

// Somar soma n.
func (c *Contador) Somar(n int64) { c.valor.Add(n) }

// Valor devolve o valor atual.
func (c *Contador) Valor() int64 { return c.valor.Load() }

// Latencia guarda as últimas maxAmostras durações e calcula percentis.
type Latencia struct {
	mu       sync.Mutex
	amostras []time.Duration
	pos      int
	total    int
}

// Observar regista uma duração.
func (l *Latencia) Observar(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.amostras) < maxAmostras {
		l.amostras = append(l.amostras, d)
	} else {
		l.amostras[l.pos] = d
		l.pos = (l.pos + 1) % maxAmostras
	}
	l.total++
}

// Percentil devolve o percentil p (0 a 100) pelo método do ponto mais próximo acima, ou 0 sem amostras.
func (l *Latencia) Percentil(p float64) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return percentil(copiaOrdenada(l.amostras), p)
}

func (l *Latencia) resumo() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	ordenadas := copiaOrdenada(l.amostras)
	return map[string]any{
		"n":      l.total,
		"p50_ms": ms(percentil(ordenadas, 50)),
		"p95_ms": ms(percentil(ordenadas, 95)),
		"p99_ms": ms(percentil(ordenadas, 99)),
		"max_ms": ms(maximo(ordenadas)),
	}
}

func copiaOrdenada(a []time.Duration) []time.Duration {
	c := make([]time.Duration, len(a))
	copy(c, a)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	return c
}

// percentil usa o método do ponto mais próximo: o índice é ceil(p/100 * n) - 1.
func percentil(ordenadas []time.Duration, p float64) time.Duration {
	n := len(ordenadas)
	if n == 0 {
		return 0
	}
	idx := int(float64(n)*p/100.0 + 0.999999999)
	if idx < 1 {
		idx = 1
	}
	if idx > n {
		idx = n
	}
	return ordenadas[idx-1]
}

func maximo(ordenadas []time.Duration) time.Duration {
	if len(ordenadas) == 0 {
		return 0
	}
	return ordenadas[len(ordenadas)-1]
}

func ms(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
