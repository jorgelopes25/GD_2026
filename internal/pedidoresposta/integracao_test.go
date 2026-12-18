//go:build integracao

package pedidoresposta

// Teste de integração contra o Kafka do Compose. Usa os tópicos pedidos-bd e respostas-bd: pára o C9 antes de correr,
// senão ele também responde. Correr com: go test -tags=integracao ./internal/pedidoresposta/...

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	topicoPedidosTeste   = "pedidos-bd"
	topicoRespostasTeste = "respostas-bd"
	tipoPedidoTeste      = "pedido_bd"
	tipoRespostaTeste    = "resposta_bd"
)

func configTeste(origem, instancia string) kafka.Config {
	brokers := "localhost:9094"
	if v := os.Getenv("KAFKA_BROKERS"); v != "" {
		brokers = v
	}
	return kafka.Config{Brokers: strings.Split(brokers, ","), Origem: origem, Instancia: instancia}
}

// ecoPedido responde com o próprio pedido (o payload é o que chegou), para se ver que cada resposta volta a quem a pediu.
func ecoPedido(_ context.Context, pedido mensagens.Envelope) any {
	return map[string]string{"pedido": string(pedido.Payload)}
}

func TestMilPedidosConcorrentesDeDoisClientesVoltamAQuemOsPediu(t *testing.T) {
	grupo := fmt.Sprintf("teste-%d", time.Now().UnixNano())
	ctxServidor, parar := context.WithCancel(context.Background())
	defer parar()
	servidorFim := make(chan error, 1)
	go func() {
		servidorFim <- Servir(ctxServidor, configTeste("eco", "eco-1"), grupo, topicoPedidosTeste, topicoRespostasTeste, tipoRespostaTeste, ecoPedido)
	}()

	a, err := NovoCliente(configTeste("cliente-a", "a-1"), topicoPedidosTeste, topicoRespostasTeste, tipoPedidoTeste)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Fechar()
	b, err := NovoCliente(configTeste("cliente-b", "b-1"), topicoPedidosTeste, topicoRespostasTeste, tipoPedidoTeste)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Fechar()

	// Aquecimento: espera até o servidor estar a responder (o grupo é novo).
	ctxAq, cancelarAq := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelarAq()
	for {
		if _, err := a.Pedir(ctxAq, "aquecimento", map[string]string{"x": "y"}); err == nil {
			break
		}
		if ctxAq.Err() != nil {
			t.Fatal("o servidor de eco não respondeu a tempo")
		}
	}

	const total = 500
	var falhas sync.Map
	var grupoEspera sync.WaitGroup
	for _, cli := range []struct {
		nome string
		c    *Cliente
	}{{"a", a}, {"b", b}} {
		for i := 0; i < total; i++ {
			grupoEspera.Add(1)
			go func(nome string, c *Cliente, i int) {
				defer grupoEspera.Done()
				ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancelar()
				marca := fmt.Sprintf("%s-%d", nome, i)
				resp, err := c.Pedir(ctx, marca, map[string]string{"marca": marca})
				if err != nil {
					falhas.Store(marca, err.Error())
					return
				}
				if !strings.Contains(string(resp.Payload), marca) {
					falhas.Store(marca, "resposta de outro pedido: "+string(resp.Payload))
				}
			}(cli.nome, cli.c, i)
		}
	}
	grupoEspera.Wait()

	conta := 0
	falhas.Range(func(k, v any) bool {
		conta++
		if conta <= 5 {
			t.Errorf("pedido %v: %v", k, v)
		}
		return true
	})
	if conta > 0 {
		t.Fatalf("%d de %d pedidos falharam ou receberam outra resposta", conta, 2*total)
	}
	parar()
	<-servidorFim
}
