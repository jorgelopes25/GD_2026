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

// Causa de um comando de sinalização (coluna causa_tipo).
const (
	CausaAtribuicao = "ATRIBUICAO"
	CausaAlerta     = "ALERTA"
)

// GravarComandoSinalizacaoParams: alocacao.gravar_comando_sinalizacao. O C9 calcula a versão (a seguinte do
// atuador) e o comando_id ("<atuador_id>-<versao>"), na mesma transação.
type GravarComandoSinalizacaoParams struct {
	AtuadorID      string                      `json:"atuador_id"`
	EstadoDesejado mensagens.EstadoSinalizacao `json:"estado_desejado"`
	CausaTipo      string                      `json:"causa_tipo"`
	CausaRef       *string                     `json:"causa_ref"` // atribuicao_id para ATRIBUIDO e ALERTA
	EmitidoEm      time.Time                   `json:"emitido_em"`
	ValidadeS      int                         `json:"validade_s"`
}

// ComandoSinalizacao é uma linha de alocacao.comando_sinalizacao. Texto é o servico_id da atribuição em causa_ref
// para ATRIBUIDO e ALERTA (não é uma coluna: o C9 lê-o da atribuição). MaisRecente diz se é a última versão do
// atuador.
type ComandoSinalizacao struct {
	ComandoID      string                      `json:"comando_id"`
	AtuadorID      string                      `json:"atuador_id"`
	EstadoDesejado mensagens.EstadoSinalizacao `json:"estado_desejado"`
	Versao         int64                       `json:"versao"`
	Texto          string                      `json:"texto"`
	CausaTipo      string                      `json:"causa_tipo"`
	CausaRef       *string                     `json:"causa_ref"`
	EmitidoEm      time.Time                   `json:"emitido_em"`
	ValidadeS      int                         `json:"validade_s"`
	Estado         mensagens.EstadoComando     `json:"estado"`
	Tentativas     int                         `json:"tentativas"`
	PublicadoEm    *time.Time                  `json:"publicado_em"`
	MaisRecente    bool                        `json:"mais_recente"`
}

// Comando devolve a mensagem a publicar em comandos-atuacao.
func (c ComandoSinalizacao) Comando() mensagens.ComandoAtuacao {
	return mensagens.ComandoAtuacao{ComandoID: c.ComandoID, AtuadorID: c.AtuadorID, EstadoDesejado: c.EstadoDesejado,
		Texto: c.Texto, Versao: c.Versao, EmitidoEm: c.EmitidoEm, ValidadeS: c.ValidadeS}
}

// MarcarComandoPublicadoParams: alocacao.marcar_comando_publicado.
type MarcarComandoPublicadoParams struct {
	ComandoID string    `json:"comando_id"`
	Agora     time.Time `json:"agora"`
}

// ListarComandosPendentesParams: alocacao.listar_comandos_pendentes devolve os PENDENTE por publicar ou publicados
// há mais do que a validade.
type ListarComandosPendentesParams struct {
	Agora time.Time `json:"agora"`
}

// MarcarComandoExpiradoParams: alocacao.marcar_comando_expirado (só se ainda PENDENTE).
type MarcarComandoExpiradoParams struct {
	ComandoID string `json:"comando_id"`
}

// AtualizarComandoParams: alocacao.atualizar_comando com a confirmação do C8. Um FALHADO com validade por expirar
// e menos de MaxTentativas fica PENDENTE para nova tentativa (tentativas+1, publicado_em a NULL).
type AtualizarComandoParams struct {
	ComandoID     string                       `json:"comando_id"`
	Versao        int64                        `json:"versao"`
	Resultado     mensagens.EstadoComando      `json:"resultado"`
	EstadoLido    *mensagens.EstadoSinalizacao `json:"estado_lido"`
	LatenciaMs    int                          `json:"latencia_ms"`
	ConfirmadoEm  time.Time                    `json:"confirmado_em"`
	MaxTentativas int                          `json:"max_tentativas"`
}

// ComandoAtualizado: Aplicada é falso para uma confirmação ignorada (versão antiga, comando já decidido ou
// desconhecido); Reenviar pede nova publicação de Comando.
type ComandoAtualizado struct {
	Aplicada bool                `json:"aplicada"`
	Reenviar bool                `json:"reenviar"`
	Comando  *ComandoSinalizacao `json:"comando"`
}
