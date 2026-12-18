// Package gestor leva os comandos do Gestor (a aplicação web, pelo C0) aos serviços pelo Kafka, e de volta.
// O lado C0 é o Cliente; o lado de cada serviço é Servir, que trata só os comandos do seu prefixo.
package gestor

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/pedidoresposta"
)

// Cliente envia comandos em nome do Gestor e espera pela resposta do serviço.
type Cliente struct {
	pr *pedidoresposta.Cliente
}

// NovoCliente liga o cliente a comandos-gestor e respostas-gestor.
func NovoCliente(cfg kafka.Config) (*Cliente, error) {
	pr, err := pedidoresposta.NovoCliente(cfg, mensagens.TopicoComandosGestor, mensagens.TopicoRespostasGestor, mensagens.TipoComandoGestor)
	if err != nil {
		return nil, err
	}
	return &Cliente{pr: pr}, nil
}

// Enviar publica o comando e devolve a resposta do serviço. Erro só quando não há resposta (prazo expirado ou
// Kafka indisponível); a resposta com sucesso=false é uma resposta normal. A chave é o correlacao_id.
func (c *Cliente) Enviar(ctx context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error) {
	bruto, err := json.Marshal(params)
	if err != nil {
		return mensagens.RespostaGestor{}, fmt.Errorf("parâmetros não serializam: %w", err)
	}
	if params == nil {
		bruto = []byte(`{}`)
	}
	cmd := mensagens.ComandoGestor{Comando: comando, Utilizador: utilizador, Parametros: bruto}
	if err := cmd.Validar(); err != nil {
		return mensagens.RespostaGestor{}, fmt.Errorf("comando inválido: %w", err)
	}
	env, err := c.pr.Pedir(ctx, "", cmd)
	if err != nil {
		return mensagens.RespostaGestor{}, fmt.Errorf("comando %s: %w", comando, err)
	}
	var r mensagens.RespostaGestor
	if err := mensagens.Desembrulhar(env, mensagens.TipoRespostaGestor, &r); err != nil {
		return mensagens.RespostaGestor{}, fmt.Errorf("resposta mal formada ao comando %s: %w", comando, err)
	}
	return r, nil
}

// Fechar liberta as ligações ao Kafka.
func (c *Cliente) Fechar() {
	c.pr.Fechar()
}
