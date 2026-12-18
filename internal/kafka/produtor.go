package kafka

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Produtor publica mensagens no envelope comum. Usa acks=all; a idempotência de escrita é a omissão do franz-go.
type Produtor struct {
	cl  *kgo.Client
	cfg Config
}

// NovoProdutor cria um produtor ligado aos brokers de cfg.
func NovoProdutor(cfg Config) (*Produtor, error) {
	opts := append(cfg.opcoesBase(), kgo.RequiredAcks(kgo.AllISRAcks()))
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("criar produtor Kafka: %w", err)
	}
	return &Produtor{cl: cl, cfg: cfg}, nil
}

// OpcaoPublicar ajusta uma publicação.
type OpcaoPublicar func(*configPublicar)

type configPublicar struct {
	correlacao string
}

// ComCorrelacao define o correlacao_id do envelope (pedidos, respostas e comandos).
func ComCorrelacao(id string) OpcaoPublicar {
	return func(c *configPublicar) { c.correlacao = id }
}

// Publicar embrulha payload num envelope, produz no tópico com a chave dada e espera pela confirmação do broker.
// Devolve o envelope publicado.
func (p *Produtor) Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...OpcaoPublicar) (mensagens.Envelope, error) {
	var c configPublicar
	for _, o := range opcoes {
		o(&c)
	}
	env, err := mensagens.NovoEnvelope(tipo, p.cfg.Origem, p.cfg.Instancia, payload, p.cfg.relogio().Agora())
	if err != nil {
		return mensagens.Envelope{}, fmt.Errorf("montar envelope: %w", err)
	}
	env.CorrelacaoID = c.correlacao

	valor, err := json.Marshal(env)
	if err != nil {
		return mensagens.Envelope{}, fmt.Errorf("serializar envelope: %w", err)
	}
	resultado := p.cl.ProduceSync(ctx, &kgo.Record{Topic: topico, Key: []byte(chave), Value: valor})
	if err := resultado.FirstErr(); err != nil {
		return mensagens.Envelope{}, fmt.Errorf("publicar em %s: %w", topico, err)
	}
	p.cfg.log().Debug("mensagem publicada", "topico", topico, "chave", chave, "tipo", tipo,
		"mensagem_id", env.MensagemID, "correlacao_id", env.CorrelacaoID)
	return env, nil
}

// Fechar liberta a ligação ao broker. Não cancela publicações em curso.
func (p *Produtor) Fechar() {
	p.cl.Close()
}

// Ligar confirma que o broker responde. Serve para não marcar o serviço como pronto antes da hora.
func (p *Produtor) Ligar(ctx context.Context) error {
	if err := p.cl.Ping(ctx); err != nil {
		return fmt.Errorf("ligar ao Kafka: %w", err)
	}
	return nil
}
