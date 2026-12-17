package mensagens

import "time"

// EstadoEspacoMsg é o estado de um espaço, publicado pelo C2 no tópico estado (chave espaco_id).
type EstadoEspacoMsg struct {
	EspacoID       string       `json:"espaco_id"`
	Estado         EstadoEspaco `json:"estado"`
	SyncStatus     SyncStatus   `json:"sync_status"`
	UltimoEventoID *string      `json:"ultimo_evento_id"`
	UltimoEventoEm *time.Time   `json:"ultimo_evento_em"`
	AlteradoEm     time.Time    `json:"alterado_em"`
}

// Validar verifica o espaço, os dois enums e o instante de alteração.
func (m EstadoEspacoMsg) Validar() error {
	if err := exigirTexto("espaco_id", m.EspacoID); err != nil {
		return err
	}
	if err := exigirEnum("estado", m.Estado); err != nil {
		return err
	}
	if err := exigirEnum("sync_status", m.SyncStatus); err != nil {
		return err
	}
	return exigirInstante("alterado_em", m.AlteradoEm)
}

// EstadoParqueMsg é a ocupação agregada de um parque (chave PARQUE:<parque_id>).
type EstadoParqueMsg struct {
	ParqueID   string    `json:"parque_id"`
	Ocupados   int       `json:"ocupados"`
	Capacidade int       `json:"capacidade"`
	AlteradoEm time.Time `json:"alterado_em"`
}

// Validar verifica o parque, a capacidade e a contagem de ocupados.
// Ocupados acima da capacidade não é erro aqui: é uma anomalia (CAPACIDADE_EXCEDIDA).
func (m EstadoParqueMsg) Validar() error {
	if err := exigirTexto("parque_id", m.ParqueID); err != nil {
		return err
	}
	if m.Capacidade < 1 {
		return valorInvalido("capacidade")
	}
	if m.Ocupados < 0 {
		return valorInvalido("ocupados")
	}
	return exigirInstante("alterado_em", m.AlteradoEm)
}
