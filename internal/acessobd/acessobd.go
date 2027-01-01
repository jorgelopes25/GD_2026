// Package acessobd é o cliente que os serviços usam para falar com o C9. Cada operação é um pedido com nome,
// nunca SQL: quem chama escolhe a operação e os parâmetros.
package acessobd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/pedidoresposta"
)

// prazoOmissao é o prazo de uma operação quando quem chama não define um.
const prazoOmissao = 5 * time.Second

// Erros comparáveis com errors.Is.
var (
	ErrTimeout       = errors.New("acesso a dados: prazo expirado")
	ErrNaoEncontrado = errors.New("acesso a dados: não encontrado")
	ErrConflito      = errors.New("acesso a dados: conflito")
	ErrDuplicado     = errors.New("acesso a dados: duplicado")
	ErrInvalido      = errors.New("acesso a dados: pedido inválido")
	ErrInterno       = errors.New("acesso a dados: erro interno")
)

// Cliente envia operações ao C9 e espera pela resposta.
type Cliente struct {
	pr *pedidoresposta.Cliente
}

// Novo liga o cliente aos tópicos pedidos-bd e respostas-bd.
func Novo(cfg kafka.Config) (*Cliente, error) {
	pr, err := pedidoresposta.NovoCliente(cfg, mensagens.TopicoPedidosBD, mensagens.TopicoRespostasBD, mensagens.TipoPedidoBD)
	if err != nil {
		return nil, err
	}
	return &Cliente{pr: pr}, nil
}

// Executar envia a operação e descodifica os dados da resposta em resultado (pode ser nil). Sem prazo no contexto,
// usa 5 s. chaveOrdenacao define a partição, para que os pedidos da mesma entidade sejam processados por ordem.
func (c *Cliente) Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error {
	if _, tem := ctx.Deadline(); !tem {
		var cancelar context.CancelFunc
		ctx, cancelar = context.WithTimeout(ctx, prazoOmissao)
		defer cancelar()
	}
	parametros, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("%w: parâmetros não serializam: %v", ErrInvalido, err)
	}
	pedido := mensagens.PedidoBD{
		PedidoID:       mensagens.NovoID(time.Now().UTC()),
		Operacao:       operacao,
		ChaveOrdenacao: chaveOrdenacao,
		Parametros:     parametros,
	}
	env, err := c.pr.Pedir(ctx, chaveOrdenacao, pedido)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: %s: %v", ErrTimeout, operacao, err)
		}
		return fmt.Errorf("%s: %w", operacao, err)
	}
	var r mensagens.RespostaBD
	if err := mensagens.Desembrulhar(env, mensagens.TipoRespostaBD, &r); err != nil {
		return fmt.Errorf("%w: resposta mal formada: %v", ErrInterno, err)
	}
	if !r.Sucesso {
		return erroDoCodigo(r.Codigo, operacao, r.Erro)
	}
	if resultado != nil && len(r.Dados) > 0 {
		if err := json.Unmarshal(r.Dados, resultado); err != nil {
			return fmt.Errorf("%w: dados da resposta: %v", ErrInterno, err)
		}
	}
	return nil
}

// Fechar liberta as ligações ao Kafka.
func (c *Cliente) Fechar() {
	c.pr.Fechar()
}

// erroDoCodigo transforma o código da resposta no erro comparável correspondente.
func erroDoCodigo(codigo mensagens.CodigoResposta, operacao, detalhe string) error {
	var base error
	switch codigo {
	case mensagens.CodigoNaoEncontrado:
		base = ErrNaoEncontrado
	case mensagens.CodigoConflito:
		base = ErrConflito
	case mensagens.CodigoDuplicado:
		base = ErrDuplicado
	case mensagens.CodigoInvalido:
		base = ErrInvalido
	default:
		base = ErrInterno
	}
	return fmt.Errorf("%w: %s: %s", base, operacao, detalhe)
}
