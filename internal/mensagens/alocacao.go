package mensagens

import "time"

// Atribuicao é a ligação de um serviço a um espaço num intervalo previsto (tópico alocacoes, chave espaco_id).
type Atribuicao struct {
	AtribuicaoID   string           `json:"atribuicao_id"`
	ServicoID      string           `json:"servico_id"`
	EspacoID       string           `json:"espaco_id"`
	InicioPrevisto time.Time        `json:"inicio_previsto"`
	FimPrevisto    time.Time        `json:"fim_previsto"`
	Estado         EstadoAtribuicao `json:"estado"`
	Motivo         string           `json:"motivo"`
	SubstituiID    *string          `json:"substitui_id"`
	OcupadoDesde   *time.Time       `json:"ocupado_desde"`
	DecididoPor    string           `json:"decidido_por"`
	DecididoEm     time.Time        `json:"decidido_em"`
}

// Validar verifica os identificadores, o estado e os instantes previstos.
func (a Atribuicao) Validar() error {
	if err := exigirTexto("atribuicao_id", a.AtribuicaoID); err != nil {
		return err
	}
	if err := exigirTexto("servico_id", a.ServicoID); err != nil {
		return err
	}
	if err := exigirTexto("espaco_id", a.EspacoID); err != nil {
		return err
	}
	if err := exigirEnum("estado", a.Estado); err != nil {
		return err
	}
	if err := exigirInstante("inicio_previsto", a.InicioPrevisto); err != nil {
		return err
	}
	return exigirInstante("fim_previsto", a.FimPrevisto)
}

// EventoAlocacao é um registo do histórico de alocação (tópico alocacoes). A atribuição vai junto quando existe.
type EventoAlocacao struct {
	Tipo       TipoEventoAlocacao `json:"tipo"`
	Atribuicao *Atribuicao        `json:"atribuicao"`
	EspacoID   string             `json:"espaco_id"`
	ServicoID  string             `json:"servico_id"`
	Descricao  string             `json:"descricao"`
	OcorridoEm time.Time          `json:"ocorrido_em"`
}

// Validar verifica o tipo, o instante e, se existir, a atribuição.
func (e EventoAlocacao) Validar() error {
	if err := exigirEnum("tipo", e.Tipo); err != nil {
		return err
	}
	if err := exigirInstante("ocorrido_em", e.OcorridoEm); err != nil {
		return err
	}
	if e.Atribuicao != nil {
		return e.Atribuicao.Validar()
	}
	return nil
}
