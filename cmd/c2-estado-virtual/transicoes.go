package main

import (
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// EstadoAtual é o estado atual de um espaço.
type EstadoAtual struct {
	Estado         mensagens.EstadoEspaco
	UltimoEventoID *string
	UltimoEventoEm *time.Time
}

// Parque é o estado do parque (ocupação e capacidade).
type Parque struct {
	ID        string
	Ocupados  int
	Capacidade int
}

// Decisao é o resultado de aplicar uma regra de transição.
type Decisao struct {
	Aplicado    bool
	EstadoNovo  *mensagens.EstadoEspaco // nil se não muda
	DeltaParque int                      // -1, 0 ou +1
	Anomalia    *mensagens.MotivoAnomalia
	Detalhe     string
}

// Decidir aplica as regras de transição de estado.
func Decidir(tipoEspaco mensagens.TipoEspaco, atual EstadoAtual, parque Parque, ev mensagens.EventoValidado) Decisao {
	// Regra 1: Verificar se o evento é atrasado.
	if atual.UltimoEventoEm != nil && ev.Timestamp.Before(*atual.UltimoEventoEm) {
		motivo := mensagens.MotivoForaDeSequencia
		return Decisao{
			Aplicado:   false,
			Anomalia:   &motivo,
			Detalhe:    "evento com timestamp anterior ao último evento registado",
		}
	}

	// Regra 2 e 3: Aplicar lógica por tipo de espaço.
	switch tipoEspaco {
	case mensagens.EspacoCais, mensagens.EspacoLugar:
		return decidirCaisOuLugar(atual, ev)

	case mensagens.EspacoAcesso:
		return decidirAcesso(atual, parque, ev)

	default:
		// Regra 4: Espaço desconhecido.
		motivo := mensagens.MotivoTransicaoInvalida
		return Decisao{
			Aplicado:   false,
			Anomalia:   &motivo,
			Detalhe:    "espaço com tipo desconhecido na topologia",
		}
	}
}

// decidirCaisOuLugar aplica as regras para cais e lugar.
func decidirCaisOuLugar(atual EstadoAtual, ev mensagens.EventoValidado) Decisao {
	switch ev.TipoEvento {
	case mensagens.EventoOcupacao:
		switch atual.Estado {
		case mensagens.EspacoLivre, mensagens.EspacoDesconhecido:
			novoEstado := mensagens.EspacoOcupado
			return Decisao{
				Aplicado:   true,
				EstadoNovo: &novoEstado,
				Detalhe:    "transição de LIVRE/DESCONHECIDO para OCUPADO",
			}
		case mensagens.EspacoOcupado:
			// Heartbeat: aplicado sem mudança.
			return Decisao{
				Aplicado:   true,
				EstadoNovo: nil, // sem mudança
				Detalhe:    "heartbeat (espaço já ocupado)",
			}
		}

	case mensagens.EventoLibertacao:
		switch atual.Estado {
		case mensagens.EspacoOcupado, mensagens.EspacoDesconhecido:
			novoEstado := mensagens.EspacoLivre
			return Decisao{
				Aplicado:   true,
				EstadoNovo: &novoEstado,
				Detalhe:    "transição de OCUPADO/DESCONHECIDO para LIVRE",
			}
		case mensagens.EspacoLivre:
			// Heartbeat: aplicado sem mudança.
			return Decisao{
				Aplicado:   true,
				EstadoNovo: nil, // sem mudança
				Detalhe:    "heartbeat (espaço já livre)",
			}
		}

	case mensagens.EventoEntrada, mensagens.EventoSaida:
		// Entrada/Saída num cais são inválidas.
		motivo := mensagens.MotivoTransicaoInvalida
		return Decisao{
			Aplicado:   false,
			Anomalia:   &motivo,
			Detalhe:    "ENTRADA/SAIDA não permitida num CAIS/LUGAR",
		}
	}

	motivo := mensagens.MotivoTransicaoInvalida
	return Decisao{
		Aplicado:   false,
		Anomalia:   &motivo,
		Detalhe:    "transição desconhecida para CAIS/LUGAR",
	}
}

// decidirAcesso aplica as regras para acesso.
func decidirAcesso(atual EstadoAtual, parque Parque, ev mensagens.EventoValidado) Decisao {
	switch ev.TipoEvento {
	case mensagens.EventoEntrada:
		if parque.Ocupados+1 > parque.Capacidade {
			motivo := mensagens.MotivoCapacidadeExcedida
			return Decisao{
				Aplicado:   false,
				Anomalia:   &motivo,
				Detalhe:    "capacidade do parque excedida",
			}
		}
		return Decisao{
			Aplicado:    true,
			EstadoNovo:  nil, // acesso não muda estado
			DeltaParque: 1,
			Detalhe:     "entrada de viatura",
		}

	case mensagens.EventoSaida:
		if parque.Ocupados == 0 {
			motivo := mensagens.MotivoTransicaoInvalida
			return Decisao{
				Aplicado:   false,
				Anomalia:   &motivo,
				Detalhe:    "saída sem entrada (parque vazio)",
			}
		}
		return Decisao{
			Aplicado:    true,
			EstadoNovo:  nil, // acesso não muda estado
			DeltaParque: -1,
			Detalhe:     "saída de viatura",
		}

	case mensagens.EventoOcupacao, mensagens.EventoLibertacao:
		// Ocupação/Libertação num acesso são inválidas.
		motivo := mensagens.MotivoTransicaoInvalida
		return Decisao{
			Aplicado:   false,
			Anomalia:   &motivo,
			Detalhe:    "OCUPACAO/LIBERTACAO não permitida num ACESSO",
		}
	}

	motivo := mensagens.MotivoTransicaoInvalida
	return Decisao{
		Aplicado:   false,
		Anomalia:   &motivo,
		Detalhe:    "transição desconhecida para ACESSO",
	}
}
