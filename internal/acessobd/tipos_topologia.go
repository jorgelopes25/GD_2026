package acessobd

import (
	"encoding/json"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Elementos da topologia, com a versão da linha na base de dados. Usados pelo C3 e pelo C9.

// ParqueTopologia é a linha de topologia.parque.
type ParqueTopologia struct {
	ParqueID           string `json:"parque_id"`
	Designacao         string `json:"designacao"`
	CapacidadeViaturas int    `json:"capacidade_viaturas"`
	Versao             int    `json:"versao"`
}

// EspacoTopologia é uma linha de topologia.espaco.
type EspacoTopologia struct {
	EspacoID          string                      `json:"espaco_id"`
	Tipo              mensagens.TipoEspaco        `json:"tipo"`
	Designacao        string                      `json:"designacao"`
	Zona              string                      `json:"zona"`
	Capacidade        int                         `json:"capacidade"`
	ComprimentoMaxM   *float64                    `json:"comprimento_max_m"`
	TiposViatura      []mensagens.TipoViatura     `json:"tipos_viatura"`
	EstadoOperacional mensagens.EstadoOperacional `json:"estado_operacional"`
	Versao            int                         `json:"versao"`
}

// FonteTopologia é uma linha de topologia.fonte.
type FonteTopologia struct {
	FonteID              string              `json:"fonte_id"`
	TipoFonte            mensagens.TipoFonte `json:"tipo_fonte"`
	EspacoID             string              `json:"espaco_id"`
	Ativa                bool                `json:"ativa"`
	IdentificadorExterno *string             `json:"identificador_externo"`
	Versao               int                 `json:"versao"`
}

// AtuadorTopologia é uma linha de topologia.atuador.
type AtuadorTopologia struct {
	AtuadorID string                `json:"atuador_id"`
	Tipo      mensagens.TipoAtuador `json:"tipo"`
	EspacoID  string                `json:"espaco_id"`
	Endereco  *string               `json:"endereco"`
	Ativo     bool                  `json:"ativo"`
	Versao    int                   `json:"versao"`
}

// ViaTopologia é uma linha de topologia.via.
type ViaTopologia struct {
	ViaID           string   `json:"via_id"`
	OrigemEspacoID  string   `json:"origem_espaco_id"`
	DestinoEspacoID string   `json:"destino_espaco_id"`
	ComprimentoM    *float64 `json:"comprimento_m"`
	Sentido         string   `json:"sentido"`
	Versao          int      `json:"versao"`
}

// TopologiaCompleta é a resposta de topologia.listar.
type TopologiaCompleta struct {
	Parque    *ParqueTopologia   `json:"parque"`
	Espacos   []EspacoTopologia  `json:"espacos"`
	Fontes    []FonteTopologia   `json:"fontes"`
	Atuadores []AtuadorTopologia `json:"atuadores"`
	Vias      []ViaTopologia     `json:"vias"`
}

// GravarParams leva o elemento a gravar e a versão que quem grava viu (0 = criar).
type GravarParams struct {
	Elemento       json.RawMessage `json:"elemento"`
	VersaoEsperada int             `json:"versao_esperada"`
}

// RemoverParams identifica o elemento a remover e a versão que quem remove viu.
type RemoverParams struct {
	Tipo           mensagens.TipoElemento `json:"tipo"`
	ID             string                 `json:"id"`
	VersaoEsperada int                    `json:"versao_esperada"`
}

// IdParams identifica um espaço.
type IdParams struct {
	EspacoID string `json:"espaco_id"`
}

// ContagemResultado é um número devolvido por uma consulta.
type ContagemResultado struct {
	N int64 `json:"n"`
}

// VaziaResultado diz se a topologia ainda não tem espaços.
type VaziaResultado struct {
	Vazia bool `json:"vazia"`
}
