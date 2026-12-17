// Package kafka dá aos serviços um produtor e um consumidor sobre o envelope comum (internal/mensagens).
// Usa franz-go. A criação automática de tópicos está desligada no broker: os tópicos vêm de scripts/criar_topicos.sh.
package kafka

import (
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Config são as opções comuns de produtores e consumidores.
type Config struct {
	Brokers   []string
	Origem    string          // componente, ex.: c1-aquisicao
	Instancia string          // hostname do contentor
	Log       *slog.Logger    // se nil, usa slog.Default()
	Relogio   relogio.Relogio // se nil, usa o relógio real
}

func (c Config) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func (c Config) relogio() relogio.Relogio {
	if c.Relogio != nil {
		return c.Relogio
	}
	return relogio.Real()
}

// opcoesBase são as opções que todos os clientes kgo partilham.
func (c Config) opcoesBase() []kgo.Opt {
	return []kgo.Opt{
		kgo.SeedBrokers(c.Brokers...),
		kgo.ClientID(c.Origem + "/" + c.Instancia),
	}
}
