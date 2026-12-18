// Package pedidoresposta é o protocolo pedido/resposta sobre Kafka usado pelo C9 e, mais tarde, pelos comandos
// do Gestor. O cliente publica um pedido e espera pela resposta com o mesmo correlacao_id. Cada instância só
// recebe as respostas que pediu, porque a chave de resposta é ChaveResposta(origem, instancia).
package pedidoresposta

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Cliente envia pedidos para um tópico e recebe as respostas de outro.
type Cliente struct {
	cfg             kafka.Config
	produtor        *kafka.Produtor
	consumidor      *kafka.Consumidor
	topicoPedidos   string
	tipoPedido      string
	cancelarLeitura context.CancelFunc
	fimLeitura      chan struct{}

	mu        sync.Mutex
	pendentes map[string]chan mensagens.Envelope
}

// NovoCliente liga o produtor e o consumidor de respostas. O consumidor começa no fim do tópico de respostas,
// com as posições lidas antes de se devolver, para não perder respostas a pedidos feitos logo a seguir.
func NovoCliente(cfg kafka.Config, topicoPedidos, topicoRespostas, tipoPedido string) (*Cliente, error) {
	ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelar()
	posicoes, err := posicoesDoFim(ctx, cfg, topicoRespostas)
	if err != nil {
		return nil, err
	}
	prod, err := kafka.NovoProdutor(cfg)
	if err != nil {
		return nil, err
	}
	cons, err := kafka.NovoConsumidor(cfg, []string{topicoRespostas}, kafka.ComPosicoes(posicoes))
	if err != nil {
		prod.Fechar()
		return nil, err
	}
	c := &Cliente{cfg: cfg, produtor: prod, consumidor: cons, topicoPedidos: topicoPedidos, tipoPedido: tipoPedido,
		pendentes: map[string]chan mensagens.Envelope{}, fimLeitura: make(chan struct{})}
	var lerCtx context.Context
	lerCtx, c.cancelarLeitura = context.WithCancel(context.Background())
	go func() {
		defer close(c.fimLeitura)
		cons.Executar(lerCtx, c.receber) // devolve quando Fechar cancela o contexto
	}()
	return c, nil
}

// relogioDe devolve o relógio da configuração, ou o real se não houver outro.
func relogioDe(cfg kafka.Config) relogio.Relogio {
	if cfg.Relogio != nil {
		return cfg.Relogio
	}
	return relogio.Real()
}

// posicoesDoFim devolve, por partição, a posição do último registo. ComPosicoes começa em posição+1, ou seja,
// no fim atual do tópico.
func posicoesDoFim(ctx context.Context, cfg kafka.Config, topico string) (map[string]map[int32]int64, error) {
	cl, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...))
	if err != nil {
		return nil, fmt.Errorf("ligar ao broker: %w", err)
	}
	defer cl.Close()
	fins, err := kadm.NewClient(cl).ListEndOffsets(ctx, topico)
	if err != nil {
		return nil, fmt.Errorf("listar fim de %s: %w", topico, err)
	}
	if err := fins.Error(); err != nil {
		return nil, fmt.Errorf("listar fim de %s: %w", topico, err)
	}
	pos := map[string]map[int32]int64{topico: {}}
	fins.Each(func(lo kadm.ListedOffset) {
		pos[lo.Topic][lo.Partition] = lo.Offset - 1
	})
	return pos, nil
}

// receber encaminha uma resposta para quem a pediu. Ignora as que não são desta instância ou já não são esperadas.
func (c *Cliente) receber(_ context.Context, m kafka.Mensagem) error {
	if m.Chave != mensagens.ChaveResposta(c.cfg.Origem, c.cfg.Instancia) {
		return nil
	}
	c.mu.Lock()
	ch, ok := c.pendentes[m.Envelope.CorrelacaoID]
	if ok {
		delete(c.pendentes, m.Envelope.CorrelacaoID)
	}
	c.mu.Unlock()
	if ok {
		ch <- m.Envelope // buffer de 1: nunca bloqueia
	}
	return nil
}

// Pedir publica o pedido e espera pela resposta com o mesmo correlacao_id. A chave de ordenação decide a partição;
// se estiver vazia, usa-se o correlacao_id. Devolve erro se o contexto expirar antes da resposta.
func (c *Cliente) Pedir(ctx context.Context, chaveOrdenacao string, payload any) (mensagens.Envelope, error) {
	id := mensagens.NovoID(relogioDe(c.cfg).Agora())
	ch := make(chan mensagens.Envelope, 1)
	c.mu.Lock()
	c.pendentes[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pendentes, id)
		c.mu.Unlock()
	}()

	chave := chaveOrdenacao
	if chave == "" {
		chave = id
	}
	if _, err := c.produtor.Publicar(ctx, c.topicoPedidos, chave, c.tipoPedido, payload, kafka.ComCorrelacao(id)); err != nil {
		return mensagens.Envelope{}, fmt.Errorf("publicar pedido: %w", err)
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		return mensagens.Envelope{}, fmt.Errorf("sem resposta ao pedido %s: %w", id, ctx.Err())
	}
}

// Fechar para a leitura das respostas e liberta as ligações.
func (c *Cliente) Fechar() {
	c.cancelarLeitura()
	<-c.fimLeitura
	c.consumidor.Fechar()
	c.produtor.Fechar()
}
