// medir-c9 mede a latência de ida e volta do C9 pelo Kafka (decisão D5): faz N pedidos sistema.ping com
// concorrência C e imprime p50, p95, p99 e máximo.
//
//	go run ./cmd/medir-c9 -n 2000 -c 20
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/registo"
)

func main() {
	n := flag.Int("n", 2000, "número de pedidos")
	c := flag.Int("c", 20, "pedidos em simultâneo")
	flag.Parse()
	if *n < 1 || *c < 1 {
		fmt.Fprintln(os.Stderr, "-n e -c têm de ser pelo menos 1")
		os.Exit(2)
	}
	config.CarregarEnv(".env")
	log := registo.Novo("medir-c9", "medicao", "warn")

	cli, err := acessobd.Novo(kafka.Config{
		Brokers:    config.Lista("KAFKA_BROKERS", []string{"localhost:9094"}),
		Origem:     "medir-c9",
		Utilizador: kafka.UtilizadorAdmin,
		Instancia:  "medicao",
		Log:        log,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "ligar ao C9:", err)
		os.Exit(1)
	}
	defer cli.Fechar()

	// Aquecimento: uma chamada que não entra na medição.
	ctxAq, cancelarAq := context.WithTimeout(context.Background(), 30*time.Second)
	if err := cli.Executar(ctxAq, "sistema.ping", "aquecimento", map[string]any{}, nil); err != nil {
		cancelarAq()
		fmt.Fprintln(os.Stderr, "o C9 não responde ao ping:", err)
		os.Exit(1)
	}
	cancelarAq()

	var latencias []time.Duration // só as respostas com sucesso
	erros := 0
	var mu sync.Mutex
	trabalho := make(chan int)
	var grupo sync.WaitGroup
	for w := 0; w < *c; w++ {
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			for i := range trabalho {
				ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
				inicio := time.Now()
				err := cli.Executar(ctx, "sistema.ping", fmt.Sprintf("medicao-%d", i), map[string]any{}, nil)
				d := time.Since(inicio)
				cancelar()
				mu.Lock()
				if err != nil {
					erros++
				} else {
					latencias = append(latencias, d)
				}
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < *n; i++ {
		trabalho <- i
	}
	close(trabalho)
	grupo.Wait()

	sort.Slice(latencias, func(i, j int) bool { return latencias[i] < latencias[j] })
	fmt.Printf("pedidos=%d concorrencia=%d erros=%d\n", *n, *c, erros)
	if len(latencias) > 0 {
		fmt.Printf("p50=%s p95=%s p99=%s max=%s\n", pct(latencias, 0.50), pct(latencias, 0.95), pct(latencias, 0.99), latencias[len(latencias)-1])
	}
}

// pct devolve o percentil p de uma lista ordenada (método do valor mais próximo).
func pct(ordenada []time.Duration, p float64) time.Duration {
	i := int(float64(len(ordenada))*p+0.5) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(ordenada) {
		i = len(ordenada) - 1
	}
	return ordenada[i]
}
