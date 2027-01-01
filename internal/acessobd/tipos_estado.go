package acessobd

import (
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TransicaoParams são os parâmetros de estado.registar_transicao, enviados pelo C2 por cada evento validado.
type TransicaoParams struct {
	Evento                 mensagens.EventoValidado `json:"evento"`
	Topico                 string                   `json:"topico"`
	Particao               int32                    `json:"particao"`
	Posicao                int64                    `json:"posicao"`
	Aplicado               bool                     `json:"aplicado"`
	EstadoNovo             *mensagens.EstadoEspaco  `json:"estado_novo"`
	UltimoEventoIDEsperado *string                  `json:"ultimo_evento_id_esperado"`
	Parque                 *DeltaParque             `json:"parque"`
}

// DeltaParque é uma variação da ocupação de um parque (+1 ao entrar, -1 ao sair).
type DeltaParque struct {
	ParqueID string `json:"parque_id"`
	Delta    int    `json:"delta"`
}

// ParqueParams identifica um parque.
type ParqueParams struct {
	ParqueID string `json:"parque_id"`
}

// IniciarParqueParams cria ou atualiza a capacidade de um parque, mantendo a ocupação atual.
type IniciarParqueParams struct {
	ParqueID   string `json:"parque_id"`
	Capacidade int    `json:"capacidade"`
}

// TopicoParams identifica um tópico (para as posições lidas).
type TopicoParams struct {
	Topico string `json:"topico"`
}

// SincronizacaoParams atualiza o estado de sincronização de uma fonte num espaço.
type SincronizacaoParams struct {
	FonteID    string               `json:"fonte_id"`
	EspacoID   string               `json:"espaco_id"`
	SyncStatus mensagens.SyncStatus `json:"sync_status"`
}

// Sincronizacao é uma linha de sincronizacao_fonte.
type Sincronizacao struct {
	FonteID        string               `json:"fonte_id"`
	EspacoID       string               `json:"espaco_id"`
	UltimoEventoEm *time.Time           `json:"ultimo_evento_em"`
	SyncStatus     mensagens.SyncStatus `json:"sync_status"`
}

// LimparProjecaoParams: a limpeza só corre com a confirmação exata "APAGAR".
type LimparProjecaoParams struct {
	Confirmacao string `json:"confirmacao"`
}

// LimpezaResultado diz quantas linhas a limpeza apagou.
type LimpezaResultado struct {
	Apagados int64 `json:"apagados"`
}
