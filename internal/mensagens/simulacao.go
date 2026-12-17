package mensagens

import "time"

// ResultadoSimulacao é o resultado de um cenário isolado, publicado pelo C7 (tópico simulacao-resultados, chave cenario_id).
// O C7 só publica resultados, nunca estado nem alocações (decisão D6).
type ResultadoSimulacao struct {
	CenarioID   string             `json:"cenario_id"`
	ResultadoID string             `json:"resultado_id"`
	Semente     int64              `json:"semente"`
	Metricas    map[string]float64 `json:"metricas"`
	Comparacao  map[string]float64 `json:"comparacao"`
	ConcluidoEm time.Time          `json:"concluido_em"`
}

// Validar verifica os identificadores e o instante de conclusão.
func (r ResultadoSimulacao) Validar() error {
	if err := exigirTexto("cenario_id", r.CenarioID); err != nil {
		return err
	}
	if err := exigirTexto("resultado_id", r.ResultadoID); err != nil {
		return err
	}
	return exigirInstante("concluido_em", r.ConcluidoEm)
}
