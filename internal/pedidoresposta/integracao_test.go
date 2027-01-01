//go:build integracao

package pedidoresposta

// Teste de integração contra o Kafka do Compose. Usa um par de tópicos temporários, criados e apagados pelo teste,
// para não escrever em pedidos-bd e respostas-bd: o C9 tentava executar os pedidos de eco e respondia também.
// Correr com: go test -tags=integracao ./internal/pedidoresposta/...

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	tipoPedidoTeste   = "pedido_bd"
	tipoRespostaTeste = "resposta_bd"
)

func brokersTeste() []string {
	brokers := "localhost:9094"
	if v := os.Getenv("KAFKA_BROKERS"); v != "" {
		brokers = v
	}
	return strings.Split(brokers, ",")
}

func configTeste(origem, instancia string) kafka.Config {
	config.CarregarEnv("../../.env") // palavra-passe do admin, que cria e apaga os tópicos
	return kafka.Config{Brokers: brokersTeste(), Origem: origem, Instancia: instancia, Utilizador: kafka.UtilizadorAdmin}
}

// topicosTemporarios cria um tópico de pedidos e um de respostas só para o teste (2 partições, como os do sistema) e
// apaga-os no fim.
func topicosTemporarios(t *testing.T) (pedidos, respostas string) {
	t.Helper()
	cl, err := configTeste("teste-integracao", "topicos").NovoCliente()
	if err != nil {
		t.Fatal(err)
	}
	adm := kadm.NewClient(cl)
	sufixo := time.Now().UnixNano()
	pedidos, respostas = fmt.Sprint("teste-pedidos-", sufixo), fmt.Sprint("teste-respostas-", sufixo)
	ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelar()
	criados, err := adm.CreateTopics(ctx, 2, 1, nil, pedidos, respostas)
	if err == nil {
		err = criados.Error()
	}
	if err != nil {
		cl.Close()
		t.Fatalf("criar os tópicos temporários: %v", err)
	}
	t.Cleanup(func() {
		defer cl.Close()
		ctx, cancelar := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancelar()
		if _, err := adm.DeleteTopics(ctx, pedidos, respostas); err != nil {
			t.Errorf("apagar os tópicos temporários: %v", err)
		}
	})
	return pedidos, respostas
}

// ecoPedido responde com o próprio pedido (o payload é o que chegou), para se ver que cada resposta volta a quem a pediu.
func ecoPedido(_ context.Context, pedido mensagens.Envelope) any {
	return map[string]string{"pedido": string(pedido.Payload)}
}

func TestMilPedidosConcorrentesDeDoisClientesVoltamAQuemOsPediu(t *testing.T) {
	grupo := fmt.Sprintf("teste-%d", time.Now().UnixNano())
	topicoPedidosTeste, topicoRespostasTeste := topicosTemporarios(t)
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
