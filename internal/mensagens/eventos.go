package mensagens

import (
	"encoding/json"
	"time"
)

// EventoFisico é o evento tal como chega ao C1, antes de validação (Tabela 5 do relatório).
type EventoFisico struct {
	EventoID   string       `json:"evento_id"`
	FonteID    string       `json:"fonte_id"`
	EspacoID   string       `json:"espaco_id"`
	ViaturaID  *string      `json:"viatura_id"`
	TipoEvento TipoEvento   `json:"tipo_evento"`
	Estado     EstadoEspaco `json:"estado,omitempty"`
	Timestamp  time.Time    `json:"timestamp"`
}

// Validar verifica campos obrigatórios, enums e a coerência entre tipo_evento e estado.
// Devolve *ErroValidacao com o motivo (CAMPO_EM_FALTA ou VALOR_INVALIDO) e o campo.
// As regras de tempo (futuro, antigo, sequência) não ficam aqui: são do C1.
func (e *EventoFisico) Validar() error {
	if err := exigirTexto("evento_id", e.EventoID); err != nil {
		return err
	}
	if err := exigirTexto("fonte_id", e.FonteID); err != nil {
		return err
	}
	if err := exigirTexto("espaco_id", e.EspacoID); err != nil {
		return err
	}
	if err := exigirEnum("tipo_evento", e.TipoEvento); err != nil {
		return err
	}
	if err := exigirEnumOpcional("estado", e.Estado); err != nil {
		return err
	}
	if err := exigirInstante("timestamp", e.Timestamp); err != nil {
		return err
	}
	return e.coerencia()
}

// coerencia aplica a regra de estado: se estado vier preenchido, tem de ser coerente com tipo_evento.
// OCUPACAO exige OCUPADO e LIBERTACAO exige LIVRE; ENTRADA e SAIDA exigem estado vazio.
// Um estado vazio é aceite: o C1 preenche-o depois de validar.
func (e *EventoFisico) coerencia() error {
	if e.Estado == "" {
		return nil
	}
	switch e.TipoEvento {
	case EventoOcupacao:
		if e.Estado != EspacoOcupado {
			return valorInvalido("estado")
		}
	case EventoLibertacao:
		if e.Estado != EspacoLivre {
			return valorInvalido("estado")
		}
	case EventoEntrada, EventoSaida:
		return valorInvalido("estado")
	}
	return nil
}

// EventoValidado é um evento que passou a validação do C1. É o que o tópico eventos-validados guarda (retenção infinita).
type EventoValidado struct {
	EventoFisico
	RecebidoEm time.Time `json:"recebido_em"`
	ValidadoEm time.Time `json:"validado_em"`
}

// Validar valida o evento físico embebido e os dois instantes do C1.
func (e *EventoValidado) Validar() error {
	if err := e.EventoFisico.Validar(); err != nil {
		return err
	}
	if err := exigirInstante("recebido_em", e.RecebidoEm); err != nil {
		return err
	}
	return exigirInstante("validado_em", e.ValidadoEm)
}

// Anomalia regista um evento ou mensagem rejeitada, com o motivo (tópico anomalias).
type Anomalia struct {
	AnomaliaID      string          `json:"anomalia_id"`
	Motivo          MotivoAnomalia  `json:"motivo"`
	Detalhe         string          `json:"detalhe"`
	Origem          string          `json:"origem"`
	EventoID        *string         `json:"evento_id"`
	FonteID         *string         `json:"fonte_id"`
	EspacoID        *string         `json:"espaco_id"`
	PayloadOriginal json.RawMessage `json:"payload_original"`
	DetetadoEm      time.Time       `json:"detetado_em"`
}

// Validar verifica o identificador, o motivo, a origem e o instante de deteção.
// payload_original, se vier preenchido, tem de ser JSON válido (JSON inválido guarda-se como string JSON).
func (a *Anomalia) Validar() error {
	if err := exigirTexto("anomalia_id", a.AnomaliaID); err != nil {
		return err
	}
	if err := exigirEnum("motivo", a.Motivo); err != nil {
		return err
	}
	if err := exigirTexto("origem", a.Origem); err != nil {
		return err
	}
	if err := exigirInstante("detetado_em", a.DetetadoEm); err != nil {
		return err
	}
	if len(a.PayloadOriginal) > 0 && !json.Valid(a.PayloadOriginal) {
		return valorInvalido("payload_original")
	}
	return nil
}
