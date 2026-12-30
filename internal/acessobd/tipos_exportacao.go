package acessobd

import "time"

// Limites da exportação e da conservação (T34).
const (
	// MaxLinhasPagina é o máximo de linhas de uma página de exportacao.consultar_*. Com linhas até cerca de 450
	// bytes, a resposta cabe no limite de 1 MB de uma mensagem Kafka.
	MaxLinhasPagina = 2000
	// MaxDiasExportacao é o período máximo de uma exportação.
	MaxDiasExportacao = 31
)

// Tipos de exportação (indicadores.exportacao.tipo).
const (
	ExportacaoMovimentos  = "MOVIMENTOS"
	ExportacaoIndicadores = "INDICADORES"
	ExportacaoAnomalias   = "ANOMALIAS"
)

// Formatos de exportação (indicadores.exportacao.formato).
const (
	FormatoCSV  = "CSV"
	FormatoJSON = "JSON"
)

// Cursor é a posição da última linha lida. A página seguinte começa logo a seguir, por (instante, identificador).
type Cursor struct {
	Em time.Time `json:"em"`
	ID string    `json:"id"`
}

// ConsultarExportacaoParams pede uma página de exportacao.consultar_<tipo>. Desde e Ate são inclusivos.
type ConsultarExportacaoParams struct {
	Desde  time.Time `json:"desde"`
	Ate    time.Time `json:"ate"`
	Depois *Cursor   `json:"depois,omitempty"`
	Limite int       `json:"limite"`
}

// PaginaExportacao: Proximo é nulo na última página.
type PaginaExportacao[L any] struct {
	Linhas  []L     `json:"linhas"`
	Proximo *Cursor `json:"proximo"`
}

// LinhaMovimento é uma linha de estado_virtual.evento_processado. viatura_pseudonimo é o viatura_id gravado, que o
// C1 já pseudonimizou.
type LinhaMovimento struct {
	EventoID          string    `json:"evento_id"`
	FonteID           string    `json:"fonte_id"`
	EspacoID          string    `json:"espaco_id"`
	ViaturaPseudonimo *string   `json:"viatura_pseudonimo"`
	TipoEvento        string    `json:"tipo_evento"`
	Estado            *string   `json:"estado"`
	TsEvento          time.Time `json:"ts_evento"`
}

// LinhaIndicador é uma linha de indicadores.indicador_utilizacao.
type LinhaIndicador struct {
	Nome          string    `json:"nome"`
	Ambito        string    `json:"ambito"`
	Valor         float64   `json:"valor"`
	Unidade       string    `json:"unidade"`
	PeriodoInicio time.Time `json:"periodo_inicio"`
	PeriodoFim    time.Time `json:"periodo_fim"`
}

// LinhaAnomalia é uma linha de indicadores.anomalia_evento, sem o conteúdo original.
type LinhaAnomalia struct {
	EventoID   *string   `json:"evento_id"`
	FonteID    *string   `json:"fonte_id"`
	EspacoID   *string   `json:"espaco_id"`
	Origem     *string   `json:"origem"`
	Motivo     string    `json:"motivo"`
	DetetadoEm time.Time `json:"detetado_em"`
}

// RegistarExportacaoParams grava a exportação e a auditoria CRIADA, na mesma transação.
type RegistarExportacaoParams struct {
	ExportacaoID string    `json:"exportacao_id"`
	Tipo         string    `json:"tipo"`
	Formato      string    `json:"formato"`
	Desde        time.Time `json:"desde"`
	Ate          time.Time `json:"ate"`
	Ficheiro     string    `json:"ficheiro"`
	Linhas       int       `json:"linhas"`
	Utilizador   string    `json:"utilizador"`
	Em           time.Time `json:"em"`
}

// RegistarDescargaParams grava a auditoria DESCARREGADA. Uma exportação que não existe é NAO_ENCONTRADO.
type RegistarDescargaParams struct {
	ExportacaoID string    `json:"exportacao_id"`
	Utilizador   string    `json:"utilizador"`
	Em           time.Time `json:"em"`
}

// ExportacaoRegistada identifica o ficheiro descarregado.
type ExportacaoRegistada struct {
	ExportacaoID string `json:"exportacao_id"`
	Tipo         string `json:"tipo"`
	Formato      string `json:"formato"`
}

// AnonimizarAntigosParams apaga o viatura_id dos eventos e das escalas anteriores a AntesDe, no máximo Limite linhas
// de cada tabela por pedido (transações curtas). Repete-se enquanto o resultado disser Restam.
type AnonimizarAntigosParams struct {
	AntesDe time.Time `json:"antes_de"`
	Limite  int       `json:"limite"`
}

// AnonimizarAntigosResultado conta as linhas alteradas neste pedido.
type AnonimizarAntigosResultado struct {
	Eventos int64 `json:"eventos"`
	Escalas int64 `json:"escalas"`
	Restam  bool  `json:"restam"`
}
