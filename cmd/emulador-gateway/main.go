// emulador-gateway faz de gateway físico dos painéis de sinalização (T29). Recebe os comandos do C8, demora
// ATRASO_MS ± 50 %, falha com probabilidade FALHA_PCT (503) e guarda o estado de cada painel. A página / mostra os
// painéis e atualiza-se a cada 2 s; /paineis devolve o mesmo em JSON. A aleatoriedade vem da SEMENTE, para os
// ensaios se repetirem.
//
//	PORTA_SAUDE=8005 PORTA_HTTP=8095 go run ./cmd/emulador-gateway
package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("emulador-gateway", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	porta := config.Inteiro("PORTA_HTTP", 8095)
	falhaPct := config.Inteiro("FALHA_PCT", 5)
	atraso := time.Duration(config.Inteiro("ATRASO_MS", 200)) * time.Millisecond
	semente := uint64(config.Inteiro("SEMENTE", 1))
	if falhaPct < 0 || falhaPct > 100 || atraso < 0 {
		return fmt.Errorf("FALHA_PCT tem de estar entre 0 e 100 e ATRASO_MS não pode ser negativo")
	}
	g := NovoGateway(b.Relogio, rand.New(rand.NewPCG(semente, 0)), falhaPct, atraso, b.Log)
	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", porta))
	if err != nil {
		return fmt.Errorf("escutar na porta %d: %w", porta, err)
	}
	srv := &http.Server{Handler: g.Rotas(), ReadHeaderTimeout: 5 * time.Second}
	erros := make(chan error, 1)
	go func() { erros <- srv.Serve(ouvinte) }()
	b.Log.Info("gateway dos painéis a escutar", "endereco", ouvinte.Addr().String(), "falha_pct", falhaPct, "atraso", atraso.String(),
		"semente", semente)
	b.MarcarPronto()
	select {
	case <-ctx.Done():
		fim, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		return srv.Shutdown(fim)
	case err := <-erros:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
