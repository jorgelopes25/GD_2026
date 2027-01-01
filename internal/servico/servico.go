// Package servico trata do arranque e da paragem comuns aos serviços: configuração, logging,
// servidor de saúde (/saude e /metricas) e sinais do sistema operativo.
package servico

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/registo"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Base reúne o que um serviço precisa para arrancar. Os campos são preenchidos por Executar.
type Base struct {
	Cfg      config.Comum
	Log      *slog.Logger
	Metricas *metricas.Registo
	Relogio  relogio.Relogio

	pronto atomic.Bool
}

// MarcarPronto faz de /saude um 200. Chamar quando o serviço já se liga ao que precisa.
func (b *Base) MarcarPronto() {
	b.pronto.Store(true)
	b.Log.Info("serviço pronto")
}

// Pronto diz se MarcarPronto já foi chamado.
func (b *Base) Pronto() bool {
	return b.pronto.Load()
}

// Executar carrega a configuração, abre o servidor de saúde na PORTA_SAUDE (0 = porta aleatória, registada no log)
// e chama arrancar. arrancar bloqueia até o contexto ser cancelado por SIGINT ou SIGTERM.
// Termina com código 1 se arrancar devolver um erro que não seja context.Canceled.
func Executar(nome string, arrancar func(ctx context.Context, b *Base) error) {
	os.Exit(correr(nome, arrancar))
}

func correr(nome string, arrancar func(ctx context.Context, b *Base) error) int {
	cfg := config.CarregarComum(nome)
	log := registo.Novo(nome, cfg.Instancia, cfg.NivelLog)
	b := &Base{Cfg: cfg, Log: log, Metricas: metricas.Novo(), Relogio: relogio.Real()}

	ctx, cancelar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelar()

	servidor, endereco, err := iniciarSaude(b)
	if err != nil {
		log.Error("não foi possível abrir o servidor de saúde", "erro", err)
		return 1
	}
	log.Info("servidor de saúde a escutar", "endereco", endereco)

	errArranque := arrancar(ctx, b)

	paragem, cancelarParagem := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelarParagem()
	if err := servidor.Shutdown(paragem); err != nil {
		log.Warn("paragem do servidor de saúde com erro", "erro", err)
	}

	if errArranque != nil && !errors.Is(errArranque, context.Canceled) {
		log.Error("serviço terminou com erro", "erro", errArranque)
		return 1
	}
	log.Info("serviço parado")
	return 0
}

// iniciarSaude abre o servidor HTTP com /saude e /metricas em segundo plano.
func iniciarSaude(b *Base) (*http.Server, string, error) {
	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", b.Cfg.PortaSaude))
	if err != nil {
		return nil, "", fmt.Errorf("escutar na porta %d: %w", b.Cfg.PortaSaude, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /saude", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !b.Pronto() {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{"estado": "a_arrancar"})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"estado": "pronto"})
	})
	mux.HandleFunc("GET /metricas", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(b.Metricas.Instantaneo())
	})

	servidor := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := servidor.Serve(ouvinte); err != nil && !errors.Is(err, http.ErrServerClosed) {
			b.Log.Error("servidor de saúde parou", "erro", err)
		}
	}()
	return servidor, ouvinte.Addr().String(), nil
}
