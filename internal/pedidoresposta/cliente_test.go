package pedidoresposta

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// clienteSemKafka monta o cliente sem ligações, para testar só o encaminhamento das respostas.
func clienteSemKafka(origem, instancia string) *Cliente {
	return &Cliente{
		cfg:       kafka.Config{Origem: origem, Instancia: instancia, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Relogio: relogio.Real()},
		pendentes: map[string]chan mensagens.Envelope{},
	}
}

func TestReceberEntregaSoAsRespostasDestaInstancia(t *testing.T) {
	c := clienteSemKafka("c0-gateway", "c0-A")
	ch := make(chan mensagens.Envelope, 1)
	c.pendentes["ID-1"] = ch

	// Resposta de outra instância: ignorada, mesmo com o correlacao_id esperado.
	outra := kafka.Mensagem{Chave: mensagens.ChaveResposta("c0-gateway", "c0-B"), Envelope: mensagens.Envelope{CorrelacaoID: "ID-1"}}
	c.receber(context.Background(), outra)
	if len(ch) != 0 {
		t.Fatal("uma resposta de outra instância não pode chegar a esta")
	}

	propria := kafka.Mensagem{Chave: mensagens.ChaveResposta("c0-gateway", "c0-A"), Envelope: mensagens.Envelope{CorrelacaoID: "ID-1"}}
	c.receber(context.Background(), propria)
	select {
	case env := <-ch:
		if env.CorrelacaoID != "ID-1" {
			t.Fatalf("correlacao = %s", env.CorrelacaoID)
		}
	case <-time.After(time.Second):
		t.Fatal("a resposta própria não foi entregue")
	}
	if _, ainda := c.pendentes["ID-1"]; ainda {
		t.Fatal("depois de entregue, o pedido deixa de estar pendente")
	}
}

func TestRespostaSemPedidoEIgnorada(t *testing.T) {
	c := clienteSemKafka("c0-gateway", "c0-A")
	sem := kafka.Mensagem{Chave: mensagens.ChaveResposta("c0-gateway", "c0-A"), Envelope: mensagens.Envelope{CorrelacaoID: "NAO-PEDIDA"}}
	if err := c.receber(context.Background(), sem); err != nil {
		t.Fatalf("uma resposta sem pedido não é erro: %v", err)
	}
}
