package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// comandosAuditados regista cada comando antes de o enviar e conclui o registo com a resposta.
// Sem registo de auditoria, o comando não é enviado.
type comandosAuditados struct {
	proximo Comandos
	bd      AcessoDados
	rel     relogio.Relogio
	log     *slog.Logger
}

func (c *comandosAuditados) Enviar(ctx context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error) {
	// Identificador próprio da auditoria: o correlacao_id do Kafka só é gerado dentro do pedidoresposta.
	auditoriaID := mensagens.NovoID(c.rel.Agora())
	if err := c.bd.Executar(ctx, "leitura.registar_auditoria", auditoriaID, acessobd.RegistarAuditoriaParams{
		CorrelacaoID: auditoriaID, Utilizador: utilizador, Comando: comando, Parametros: semSegredos(params),
	}, nil); err != nil {
		return mensagens.RespostaGestor{}, fmt.Errorf("registar auditoria: %w", err)
	}

	resp, err := c.proximo.Enviar(ctx, comando, utilizador, params)

	fim := acessobd.ConcluirAuditoriaParams{CorrelacaoID: auditoriaID, Sucesso: err == nil && resp.Sucesso}
	if err != nil {
		fim.Erro = err.Error()
	} else if !resp.Sucesso {
		fim.Erro = resp.Erro
	}
	// Mesmo que o pedido HTTP tenha expirado, o registo fica concluído.
	if errC := c.bd.Executar(context.WithoutCancel(ctx), "leitura.concluir_auditoria", auditoriaID, fim, nil); errC != nil {
		c.log.Warn("auditoria por concluir", "correlacao_id", auditoriaID, "comando", comando, "erro", errC)
	}
	return resp, err
}

// semSegredos serializa os parâmetros com os campos sensíveis tapados, a qualquer profundidade.
func semSegredos(params any) json.RawMessage {
	b, err := json.Marshal(params)
	if err != nil || params == nil {
		return json.RawMessage(`{}`)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return json.RawMessage(`{}`)
	}
	limpo, err := json.Marshal(tapar(v))
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return limpo
}

func tapar(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if campoSensivel(k) {
				x[k] = "***"
			} else {
				x[k] = tapar(val)
			}
		}
	case []any:
		for i := range x {
			x[i] = tapar(x[i])
		}
	}
	return v
}

func campoSensivel(chave string) bool {
	k := strings.ToLower(chave)
	for _, p := range []string{"palavra_passe", "password", "senha", "segredo", "token", "hash"} {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}
