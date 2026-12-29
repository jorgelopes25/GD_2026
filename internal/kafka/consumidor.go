package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Mensagem é uma mensagem recebida, com a sua origem no broker.
type Mensagem struct {
	Topico   string
	Particao int32
	Posicao  int64
	Chave    string
	Envelope mensagens.Envelope
}

// Tratador processa uma mensagem. Devolver nil avança; ErrDescartar salta a mensagem;
// outro erro repete a mensagem com atraso crescente, sem avançar.
type Tratador func(ctx context.Context, m Mensagem) error

// ErrDescartar sinaliza ao consumidor que a mensagem é venenosa e deve ser saltada.
var ErrDescartar = errors.New("mensagem descartada")

const (
	atrasoInicial   = 100 * time.Millisecond
	atrasoMaximo    = 10 * time.Second
	intervaloCommit = 500 * time.Millisecond
)

// proximoAtraso dobra o atraso até ao máximo.
func proximoAtraso(atual time.Duration) time.Duration {
	n := atual * 2
	if n > atrasoMaximo {
		return atrasoMaximo
	}
	return n
}

// Consumidor lê tópicos com grupo (commit dos offsets) ou sem grupo (posição controlada pelo serviço).
type Consumidor struct {
	cfg     Config
	cl      *kgo.Client
	grupo   string
	topicos []string
}

type modoInicio int

const (
	inicioNoInicio modoInicio = iota
	inicioNoFim
	inicioInstante
	inicioPosicoes
)

type opcoesConsumidor struct {
	grupo    string
	modo     modoInicio
	instante time.Time
	posicoes map[string]map[int32]int64
}

// OpcaoConsumidor ajusta o consumidor.
type OpcaoConsumidor func(*opcoesConsumidor)

// ComGrupo usa um grupo de consumidores, com commit manual dos offsets depois de tratar cada mensagem.
func ComGrupo(grupo string) OpcaoConsumidor {
	return func(o *opcoesConsumidor) { o.grupo = grupo }
}

// ComPosicoes começa cada partição em pos+1, sem grupo. Partições que não estão no mapa começam no início.
func ComPosicoes(pos map[string]map[int32]int64) OpcaoConsumidor {
	return func(o *opcoesConsumidor) {
		o.modo = inicioPosicoes
		o.posicoes = pos
	}
}

// DesdeOInicio começa no primeiro registo de cada partição, sem grupo.
func DesdeOInicio() OpcaoConsumidor {
	return func(o *opcoesConsumidor) { o.modo = inicioNoInicio }
}

// DesdeOFim começa no fim de cada partição. Com ComGrupo, só vale para um grupo ainda sem posições guardadas:
// em vez de ler a história toda, começa no fim (um grupo que já guardou posições continua onde ficou).
func DesdeOFim() OpcaoConsumidor {
	return func(o *opcoesConsumidor) { o.modo = inicioNoFim }
}

// DesdeInstante começa no primeiro registo com instante igual ou posterior a t, sem grupo.
func DesdeInstante(t time.Time) OpcaoConsumidor {
	return func(o *opcoesConsumidor) {
		o.modo = inicioInstante
		o.instante = t
	}
}

// NovoConsumidor cria um consumidor dos tópicos indicados.
func NovoConsumidor(cfg Config, topicos []string, opcoes ...OpcaoConsumidor) (*Consumidor, error) {
	var o opcoesConsumidor
	for _, f := range opcoes {
		f(&o)
	}
	if len(topicos) == 0 {
		return nil, errors.New("criar consumidor: nenhum tópico indicado")
	}

	if o.grupo != "" {
		reposicao := kgo.NewOffset().AtStart()
		if o.modo == inicioNoFim {
			reposicao = kgo.NewOffset().AtEnd()
		}
		opts := append(cfg.opcoesBase(),
			kgo.ConsumerGroup(o.grupo),
			kgo.ConsumeTopics(topicos...),
			kgo.DisableAutoCommit(),
			kgo.ConsumeResetOffset(reposicao),
		)
		cl, err := kgo.NewClient(opts...)
		if err != nil {
			return nil, fmt.Errorf("criar consumidor do grupo %s: %w", o.grupo, err)
		}
		return &Consumidor{cfg: cfg, cl: cl, grupo: o.grupo, topicos: topicos}, nil
	}

	particoes, err := listarParticoes(cfg, topicos, o)
	if err != nil {
		return nil, err
	}
	cl, err := kgo.NewClient(append(cfg.opcoesBase(), kgo.ConsumePartitions(particoes))...)
	if err != nil {
		return nil, fmt.Errorf("criar consumidor sem grupo: %w", err)
	}
	return &Consumidor{cfg: cfg, cl: cl, topicos: topicos}, nil
}

// listarParticoes calcula o offset inicial de cada partição, pelo modo pedido.
func listarParticoes(cfg Config, topicos []string, o opcoesConsumidor) (map[string]map[int32]kgo.Offset, error) {
	ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelar()

	cl, err := kgo.NewClient(cfg.opcoesBase()...)
	if err != nil {
		return nil, fmt.Errorf("ligar ao broker para listar partições: %w", err)
	}
	defer cl.Close()

	fins, err := kadm.NewClient(cl).ListEndOffsets(ctx, topicos...)
	if err != nil {
		return nil, fmt.Errorf("listar partições: %w", err)
	}
	if err := fins.Error(); err != nil {
		return nil, fmt.Errorf("listar partições: %w", err)
	}

	particoes := map[string]map[int32]kgo.Offset{}
	fins.Each(func(lo kadm.ListedOffset) {
		if particoes[lo.Topic] == nil {
			particoes[lo.Topic] = map[int32]kgo.Offset{}
		}
		particoes[lo.Topic][lo.Partition] = offsetInicial(lo.Topic, lo.Partition, o)
	})
	return particoes, nil
}

func offsetInicial(topico string, particao int32, o opcoesConsumidor) kgo.Offset {
	switch o.modo {
	case inicioNoFim:
		return kgo.NewOffset().AtEnd()
	case inicioInstante:
		return kgo.NewOffset().AfterMilli(o.instante.UnixMilli())
	case inicioPosicoes:
		if p, ok := o.posicoes[topico][particao]; ok && p >= 0 {
			return kgo.NewOffset().At(p + 1)
		}
	}
	return kgo.NewOffset().AtStart()
}

// Executar bloqueia até ctx terminar. Para cada registo: lê o envelope (mensagem inválida: log de erro e salta),
// chama o tratador e, com grupo, marca o registo para commit depois de tratado.
// A entrega é pelo menos uma vez: se o processo cair entre tratar e fazer commit, a mensagem volta a chegar.
func (c *Consumidor) Executar(ctx context.Context, t Tratador) error {
	if c.grupo != "" {
		go c.commitPeriodico(ctx)
	}
	for {
		fetches := c.cl.PollFetches(ctx)
		if ctx.Err() != nil {
			c.commitFinal()
			return ctx.Err()
		}
		if fetches.IsClientClosed() {
			c.commitFinal()
			return nil
		}
		for _, e := range fetches.Errors() {
			c.cfg.log().Error("erro ao ler partição", "topico", e.Topic, "particao", e.Partition, "erro", e.Err)
		}

		var errTratar error
		fetches.EachRecord(func(r *kgo.Record) {
			if errTratar != nil {
				return
			}
			errTratar = c.tratar(ctx, r, t)
		})
		if errTratar != nil {
			c.commitFinal()
			return errTratar
		}
	}
}

// tratar processa um registo. Devolve erro só se o contexto terminou.
func (c *Consumidor) tratar(ctx context.Context, r *kgo.Record, t Tratador) error {
	log := c.cfg.log().With("topico", r.Topic, "particao", r.Partition, "posicao", r.Offset)

	var env mensagens.Envelope
	if err := json.Unmarshal(r.Value, &env); err != nil {
		log.Error("mensagem inválida (JSON); saltada", "erro", err)
		c.marcar(r)
		return nil
	}
	if env.VersaoEsquema != mensagens.VersaoEsquemaAtual {
		log.Error("versão de esquema não suportada; saltada", "versao_esquema", env.VersaoEsquema)
		c.marcar(r)
		return nil
	}

	m := Mensagem{Topico: r.Topic, Particao: r.Partition, Posicao: r.Offset, Chave: string(r.Key), Envelope: env}
	atraso := atrasoInicial
	for {
		err := t(ctx, m)
		if err == nil {
			c.marcar(r)
			return nil
		}
		if errors.Is(err, ErrDescartar) {
			log.Warn("mensagem descartada pelo tratador", "tipo", env.Tipo, "erro", err)
			c.marcar(r)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Warn("erro ao tratar mensagem; a repetir", "tipo", env.Tipo, "erro", err, "atraso", atraso.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.cfg.relogio().Apos(atraso):
		}
		atraso = proximoAtraso(atraso)
	}
}

// marcar regista o offset do registo para o próximo commit. Sem grupo não há commit.
func (c *Consumidor) marcar(r *kgo.Record) {
	if c.grupo != "" {
		c.cl.MarkCommitRecords(r)
	}
}

func (c *Consumidor) commitPeriodico(ctx context.Context) {
	t := c.cfg.relogio().NovoTicker(intervaloCommit)
	defer t.Parar()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			if err := c.cl.CommitUncommittedOffsets(ctx); err != nil && ctx.Err() == nil {
				c.cfg.log().Warn("commit de offsets falhou", "grupo", c.grupo, "erro", err)
			}
		}
	}
}

// commitFinal faz commit do que já foi tratado antes de parar.
func (c *Consumidor) commitFinal() {
	if c.grupo == "" {
		return
	}
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	if err := c.cl.CommitUncommittedOffsets(ctx); err != nil {
		c.cfg.log().Warn("commit final de offsets falhou", "grupo", c.grupo, "erro", err)
	}
}

// Fechar faz o último commit e liberta a ligação.
func (c *Consumidor) Fechar() {
	c.commitFinal()
	c.cl.Close()
}
