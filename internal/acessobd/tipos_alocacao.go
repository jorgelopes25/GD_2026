package acessobd

import (
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// alocacao.gravar_escala recebe uma mensagens.Escala (upsert pela chave servico_id) e responde {}.

// ListarEscalasParams filtra as escalas pela chegada prevista: desde (obrigatório) e até (opcional), inclusivos.
// A resposta é []mensagens.Escala, por chegada prevista e servico_id.
type ListarEscalasParams struct {
	Desde time.Time  `json:"desde"`
	Ate   *time.Time `json:"ate"`
}

// alocacao.gravar_atribuicao recebe uma mensagens.Atribuicao (INSERT; já existe → DUPLICADO) e responde {}.
// A escala do serviço tem de estar gravada antes (chave estrangeira).

// AtualizarAtribuicaoParams muda o estado de uma atribuição, só se estiver no estado esperado (senão CONFLITO;
// se não existir, NAO_ENCONTRADO). Os campos opcionais a nil ficam como estão. Agora é o instante da alteração
// (atualizada_em). A resposta é a mensagens.Atribuicao como ficou.
type AtualizarAtribuicaoParams struct {
	AtribuicaoID   string                     `json:"atribuicao_id"`
	Estado         mensagens.EstadoAtribuicao `json:"estado"`
	EstadoEsperado mensagens.EstadoAtribuicao `json:"estado_esperado"`
	OcupadoDesde   *time.Time                 `json:"ocupado_desde,omitempty"`
	Motivo         *string                    `json:"motivo,omitempty"`
	DecididoPor    *string                    `json:"decidido_por,omitempty"`
	DecididoEm     *time.Time                 `json:"decidido_em,omitempty"`
	Agora          time.Time                  `json:"agora"`
}

// ListarAtribuicoesParams lista as atribuições nos estados pedidos (pelo menos um). Com desde, só as que acabam
// (fim previsto) nesse instante ou depois. A resposta é []mensagens.Atribuicao, por início previsto e id.
type ListarAtribuicoesParams struct {
	Estados []mensagens.EstadoAtribuicao `json:"estados"`
	Desde   *time.Time                   `json:"desde,omitempty"`
}

// ConfirmarRealocacaoParams confirma uma proposta de realocação: numa só transação, a proposta passa de PROPOSTA
// a ATIVA (decidida pelo utilizador) e a original de ATIVA a REALOCADA. Se alguma não estiver no estado esperado,
// nada muda e a resposta é CONFLITO.
type ConfirmarRealocacaoParams struct {
	PropostaID string    `json:"proposta_id"`
	OriginalID string    `json:"original_id"`
	Utilizador string    `json:"utilizador"`
	Agora      time.Time `json:"agora"`
}

// RealocacaoConfirmada é a resposta de alocacao.confirmar_realocacao: as duas atribuições como ficaram.
type RealocacaoConfirmada struct {
	Proposta mensagens.Atribuicao `json:"proposta"`
	Original mensagens.Atribuicao `json:"original"`
}
