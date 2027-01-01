package acessobd

import (
	"encoding/json"
	"time"
)

// GravarPrevisaoParams grava uma previsão em previsao.registo_previsao. HorizonteMin é o maior horizonte;
// Resultado é a mensagem Previsao completa.
type GravarPrevisaoParams struct {
	CalculadaEm  time.Time       `json:"calculada_em"`
	HorizonteMin int             `json:"horizonte_min"`
	Resultado    json.RawMessage `json:"resultado"`
}

// PrevisaoGravada é a resposta de previsao.gravar.
type PrevisaoGravada struct {
	PrevisaoID int64 `json:"previsao_id"`
}
