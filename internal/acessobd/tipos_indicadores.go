package acessobd

import (
	"encoding/json"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// MaxIndicadoresLote é o máximo de indicadores de um indicadores.gravar_indicadores.
const MaxIndicadoresLote = 1000

// GravarIndicadoresParams grava um ciclo de indicadores (indicadores.indicador_utilizacao). Uma linha com o
// mesmo nome, âmbito e periodo_fim é atualizada: repetir o ciclo não cria linhas novas. valor_anterior e
// variacao_pct não se guardam: são o valor da linha com periodo_fim uma janela antes.
type GravarIndicadoresParams struct {
	Indicadores []mensagens.Indicador `json:"indicadores"`
}

// Limites da listagem de anomalias.
const (
	LimiteAnomaliasOmissao = 100
	LimiteAnomaliasMaximo  = 500
)

// GravarAnomaliaParams grava uma anomalia publicada em `anomalias` (indicadores.anomalia_evento).
// AnomaliaUID é o anomalia_id da mensagem: uma reentrega com o mesmo identificador responde DUPLICADO.
// Motivo é "<MOTIVO>: <detalhe>", no máximo 255 caracteres.
type GravarAnomaliaParams struct {
	AnomaliaUID     string          `json:"anomalia_uid"`
	EventoID        *string         `json:"evento_id"`
	FonteID         *string         `json:"fonte_id"`
	EspacoID        *string         `json:"espaco_id"`
	Origem          string          `json:"origem"`
	PayloadOriginal json.RawMessage `json:"payload_original"`
	Motivo          string          `json:"motivo"`
	DetetadoEm      time.Time       `json:"detetado_em"`
}

// ListarAnomaliasParams são os filtros de indicadores.listar_anomalias (o comando do Gestor e a operação do C9).
// Todos opcionais; Motivo é o código (ex. SENSOR_DESCONHECIDO); Limite 0 = 100, máximo 500.
type ListarAnomaliasParams struct {
	FonteID *string    `json:"fonte_id,omitempty"`
	Motivo  *string    `json:"motivo,omitempty"`
	Desde   *time.Time `json:"desde,omitempty"`
	Ate     *time.Time `json:"ate,omitempty"`
	Limite  int        `json:"limite,omitempty"`
}

// AnomaliaRegistada é uma linha de indicadores.anomalia_evento.
type AnomaliaRegistada struct {
	AnomaliaUID     *string         `json:"anomalia_uid"`
	EventoID        *string         `json:"evento_id"`
	FonteID         *string         `json:"fonte_id"`
	EspacoID        *string         `json:"espaco_id"`
	Origem          *string         `json:"origem"`
	Motivo          string          `json:"motivo"`
	PayloadOriginal json.RawMessage `json:"payload_original"`
	DetetadoEm      time.Time       `json:"detetado_em"`
}

// Tipos de regra de alerta (indicadores.regra_alerta.tipo).
const (
	RegraLimiar = "LIMIAR" // compara um indicador com um limiar, durante duracao_s seguidos
	RegraEvento = "EVENTO" // reage a uma mensagem (conflito, previsão, estado, anomalia)
)

// RegraAlerta é uma versão de uma regra de alerta (indicadores.regra_alerta). Uma regra nunca se altera: cada
// gravação acrescenta a versão seguinte. Ambito nulo numa regra LIMIAR: todos os âmbitos do indicador.
type RegraAlerta struct {
	RegraID    string               `json:"regra_id"`
	Versao     int                  `json:"versao"`
	Nome       string               `json:"nome"`
	Tipo       string               `json:"tipo"`
	Metrica    string               `json:"metrica"`
	Ambito     *string              `json:"ambito"`
	Operador   *string              `json:"operador"`
	Limiar     *float64             `json:"limiar"`
	DuracaoS   int                  `json:"duracao_s"`
	Severidade mensagens.Severidade `json:"severidade"`
	Ativa      bool                 `json:"ativa"`
	CriadaPor  string               `json:"criada_por"`
	CriadaEm   time.Time            `json:"criada_em"`
}

// GravarRegraParams grava a versão seguinte de uma regra. VersaoEsperada é a versão que quem edita viu (0 para
// uma regra nova): se entretanto outra foi gravada, a operação responde CONFLITO. Versao, CriadaPor e CriadaEm
// da regra são preenchidos pela operação (CriadaPor e CriadaEm vêm de Utilizador e Agora).
type GravarRegraParams struct {
	Regra          RegraAlerta `json:"regra"`
	VersaoEsperada int         `json:"versao_esperada"`
	Utilizador     string      `json:"utilizador"`
	Agora          time.Time   `json:"agora"`
}

// AtualizarAlertaParams muda o estado de um alerta, só se ainda estiver em DeEstado (senão CONFLITO; alerta que
// não existe: NAO_ENCONTRADO). Em RECONHECIDO grava quem e quando; em RESOLVIDO, quando.
type AtualizarAlertaParams struct {
	AlertaID       string                 `json:"alerta_id"`
	DeEstado       mensagens.EstadoAlerta `json:"de_estado"`
	Estado         mensagens.EstadoAlerta `json:"estado"`
	ReconhecidoPor *string                `json:"reconhecido_por,omitempty"`
	Em             time.Time              `json:"em"`
}
