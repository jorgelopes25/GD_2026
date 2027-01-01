package mensagens

import "time"

// Escala é uma chegada ou partida prevista, vinda do Sistema de Escalas Horárias (tópico escalas).
type Escala struct {
	ServicoID       string      `json:"servico_id"`
	ViaturaID       *string     `json:"viatura_id"`
	TipoViatura     TipoViatura `json:"tipo_viatura"`
	ComprimentoM    float64     `json:"comprimento_m"`
	EspacoPreferido *string     `json:"espaco_preferido"`
	ChegadaPrevista time.Time   `json:"chegada_prevista"`
	PartidaPrevista time.Time   `json:"partida_prevista"`
	RecebidaEm      time.Time   `json:"recebida_em"`
}

// Validar verifica o identificador do serviço, a classe da viatura, o comprimento e os instantes.
// A ordem entre chegada e partida é uma regra de tempo e fica no C1.
func (e Escala) Validar() error {
	if err := exigirTexto("servico_id", e.ServicoID); err != nil {
		return err
	}
	if err := exigirEnum("tipo_viatura", e.TipoViatura); err != nil {
		return err
	}
	if err := exigirPositivo("comprimento_m", e.ComprimentoM); err != nil {
		return err
	}
	if err := exigirInstante("chegada_prevista", e.ChegadaPrevista); err != nil {
		return err
	}
	if err := exigirInstante("partida_prevista", e.PartidaPrevista); err != nil {
		return err
	}
	return exigirInstante("recebida_em", e.RecebidaEm)
}
