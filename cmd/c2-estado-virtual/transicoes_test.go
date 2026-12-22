package main

import (
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// ptrStr retorna um ponteiro para uma string.
func ptrStr(s string) *string { return &s }

// ptrTime retorna um ponteiro para um time.Time.
func ptrTime(t time.Time) *time.Time { return &t }

// criarEvento cria um evento para o teste.
func criarEvento(id string, tipo mensagens.TipoEvento, timestamp time.Time) mensagens.EventoValidado {
	return mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{
			EventoID:   id,
			FonteID:    "FONTE-TESTE",
			EspacoID:   "ESPACO-TESTE",
			TipoEvento: tipo,
			Timestamp:  timestamp,
		},
		RecebidoEm: timestamp,
		ValidadoEm: timestamp,
	}
}

func TestDecidirEventoAtrasado(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	t2 := t0.Add(2 * time.Second)

	atual := EstadoAtual{
		Estado:         mensagens.EspacoOcupado,
		UltimoEventoEm: ptrTime(t2),
	}

	// Evento com timestamp anterior.
	ev := criarEvento("EVT-01", mensagens.EventoOcupacao, t0)

	parque := Parque{ID: "PARQUE", Ocupados: 1, Capacidade: 100}
	decisao := Decidir(mensagens.EspacoCais, atual, parque, ev)

	if decisao.Aplicado {
		t.Fatal("evento atrasado deveria não ser aplicado")
	}
	if decisao.Anomalia == nil || *decisao.Anomalia != mensagens.MotivoForaDeSequencia {
		t.Fatalf("esperava anomalia FORA_DE_SEQUENCIA, obtive %v", decisao.Anomalia)
	}
}

func TestDecidirCaisOcupacao(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	ev := criarEvento("EVT-01", mensagens.EventoOcupacao, t0)
	parque := Parque{ID: "PARQUE", Ocupados: 0, Capacidade: 100}

	testes := []struct {
		nome          string
		estadoAtual   mensagens.EstadoEspaco
		esperaEstado  *mensagens.EstadoEspaco
		esperaMuda    bool
	}{
		{"LIVRE para OCUPADO", mensagens.EspacoLivre, ptrEstado(mensagens.EspacoOcupado), true},
		{"DESCONHECIDO para OCUPADO", mensagens.EspacoDesconhecido, ptrEstado(mensagens.EspacoOcupado), true},
		{"OCUPADO (heartbeat)", mensagens.EspacoOcupado, nil, false},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			atual := EstadoAtual{Estado: teste.estadoAtual}
			decisao := Decidir(mensagens.EspacoCais, atual, parque, ev)

			if !decisao.Aplicado {
				t.Fatal("evento deveria ser aplicado")
			}
			if (decisao.EstadoNovo == nil) != (teste.esperaEstado == nil) {
				t.Fatalf("esperava muda=%v, obtive muda=%v", teste.esperaMuda, decisao.EstadoNovo != nil)
			}
			if teste.esperaEstado != nil && *decisao.EstadoNovo != *teste.esperaEstado {
				t.Fatalf("esperava estado %v, obtive %v", *teste.esperaEstado, *decisao.EstadoNovo)
			}
		})
	}
}

func TestDecidirCaisLibertacao(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	ev := criarEvento("EVT-01", mensagens.EventoLibertacao, t0)
	parque := Parque{ID: "PARQUE", Ocupados: 1, Capacidade: 100}

	testes := []struct {
		nome         string
		estadoAtual  mensagens.EstadoEspaco
		esperaEstado *mensagens.EstadoEspaco
	}{
		{"OCUPADO para LIVRE", mensagens.EspacoOcupado, ptrEstado(mensagens.EspacoLivre)},
		{"DESCONHECIDO para LIVRE", mensagens.EspacoDesconhecido, ptrEstado(mensagens.EspacoLivre)},
		{"LIVRE (heartbeat)", mensagens.EspacoLivre, nil},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			atual := EstadoAtual{Estado: teste.estadoAtual}
			decisao := Decidir(mensagens.EspacoCais, atual, parque, ev)

			if !decisao.Aplicado {
				t.Fatal("evento deveria ser aplicado")
			}
			if (decisao.EstadoNovo == nil) != (teste.esperaEstado == nil) {
				t.Fatalf("muda estado: esperado %v, obtive %v", teste.esperaEstado != nil, decisao.EstadoNovo != nil)
			}
		})
	}
}

func TestDecidirCaisEntradaSaidaInvalida(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	parque := Parque{ID: "PARQUE", Ocupados: 1, Capacidade: 100}
	atual := EstadoAtual{Estado: mensagens.EspacoOcupado}

	testes := []struct {
		nome  string
		tipo  mensagens.TipoEvento
	}{
		{"ENTRADA num CAIS", mensagens.EventoEntrada},
		{"SAIDA num CAIS", mensagens.EventoSaida},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			ev := criarEvento("EVT-01", teste.tipo, t0)
			decisao := Decidir(mensagens.EspacoCais, atual, parque, ev)

			if decisao.Aplicado {
				t.Fatal("evento não deveria ser aplicado")
			}
			if decisao.Anomalia == nil || *decisao.Anomalia != mensagens.MotivoTransicaoInvalida {
				t.Fatalf("esperava anomalia TRANSICAO_INVALIDA, obtive %v", decisao.Anomalia)
			}
		})
	}
}

func TestDecidirAcessoEntrada(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	ev := criarEvento("EVT-01", mensagens.EventoEntrada, t0)
	atual := EstadoAtual{Estado: mensagens.EspacoDesconhecido}

	testes := []struct {
		nome           string
		ocupados       int
		capacidade     int
		esperaAplicado bool
		esperaAnomalia *mensagens.MotivoAnomalia
		esperaDelta    int
	}{
		{"entrada com espaço", 50, 100, true, nil, 1},
		{"entrada com espaço cheio", 100, 100, false, ptrMotivo(mensagens.MotivoCapacidadeExcedida), 0},
		{"entrada no limite", 99, 100, true, nil, 1}, // 99+1 = 100, que é <= capacidade
		{"entrada ultrapassando", 100, 100, false, ptrMotivo(mensagens.MotivoCapacidadeExcedida), 0},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			parque := Parque{ID: "PARQUE", Ocupados: teste.ocupados, Capacidade: teste.capacidade}
			decisao := Decidir(mensagens.EspacoAcesso, atual, parque, ev)

			if decisao.Aplicado != teste.esperaAplicado {
				t.Fatalf("esperava aplicado=%v, obtive %v", teste.esperaAplicado, decisao.Aplicado)
			}
			if decisao.DeltaParque != teste.esperaDelta {
				t.Fatalf("esperava delta=%d, obtive %d", teste.esperaDelta, decisao.DeltaParque)
			}
			if (decisao.Anomalia == nil) != (teste.esperaAnomalia == nil) {
				t.Fatalf("anomalia: esperado %v, obtive %v", teste.esperaAnomalia, decisao.Anomalia)
			}
		})
	}
}

func TestDecidirAcessoSaida(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	ev := criarEvento("EVT-01", mensagens.EventoSaida, t0)
	atual := EstadoAtual{Estado: mensagens.EspacoDesconhecido}

	testes := []struct {
		nome           string
		ocupados       int
		esperaAplicado bool
		esperaAnomalia *mensagens.MotivoAnomalia
		esperaDelta    int
	}{
		{"saída com ocupação", 50, true, nil, -1},
		{"saída com parque vazio", 0, false, ptrMotivo(mensagens.MotivoTransicaoInvalida), 0},
	}

	for _, teste := range testes {
		t.Run(teste.nome, func(t *testing.T) {
			parque := Parque{ID: "PARQUE", Ocupados: teste.ocupados, Capacidade: 100}
			decisao := Decidir(mensagens.EspacoAcesso, atual, parque, ev)

			if decisao.Aplicado != teste.esperaAplicado {
				t.Fatalf("esperava aplicado=%v, obtive %v", teste.esperaAplicado, decisao.Aplicado)
			}
			if decisao.DeltaParque != teste.esperaDelta {
				t.Fatalf("esperava delta=%d, obtive %d", teste.esperaDelta, decisao.DeltaParque)
			}
		})
	}
}

// Funções auxiliares.

func ptrEstado(e mensagens.EstadoEspaco) *mensagens.EstadoEspaco {
	return &e
}

func ptrMotivo(m mensagens.MotivoAnomalia) *mensagens.MotivoAnomalia {
	return &m
}

// TestRetomaAposParagem testa que o estado é retomado corretamente após uma paragem (event sourcing).
func TestRetomaAposParagem(t *testing.T) {
	// Simular um cenário: aplicador processa eventos, paragem, e retoma.
	topologia := NovaTopologia()
	topologia.AplicarEspaco(mensagens.Espaco{EspacoID: "CAIS-01", Tipo: mensagens.EspacoCais})
	cache := NovoCache()

	// Simular primeiro processamento.
	t0 := time.Now()
	ev1 := criarEvento("EVT001", mensagens.EventoOcupacao, t0)
	ev1.EspacoID = "CAIS-01"

	// Estado inicial: DESCONHECIDO.
	estadoAtual := EstadoAtual{
		Estado:         mensagens.EspacoDesconhecido,
		UltimoEventoID: nil,
		UltimoEventoEm: nil,
	}

	parque := Parque{ID: "PARQUE", Ocupados: 0, Capacidade: 100}
	decisao1 := Decidir(mensagens.EspacoCais, estadoAtual, parque, ev1)

	if !decisao1.Aplicado || *decisao1.EstadoNovo != mensagens.EspacoOcupado {
		t.Fatalf("esperava OCUPADO, obtive %v", decisao1.EstadoNovo)
	}

	// Atualizar cache com resultado do primeiro evento.
	cache.AtualizarEspaco(EstadoEspaco{
		ID:             ev1.EspacoID,
		Estado:         *decisao1.EstadoNovo,
		UltimoEventoID: &ev1.EventoID,
		UltimoEventoEm: ptrInt64(ev1.Timestamp.UnixNano()),
	})

	// Simular paragem e retoma: recuperar estado do cache.
	estadoRetomado, existe := cache.ObterEspaco("CAIS-01")
	if !existe {
		t.Fatalf("estado não encontrado no cache após paragem")
	}

	if estadoRetomado.Estado != mensagens.EspacoOcupado {
		t.Fatalf("esperava OCUPADO após retoma, obtive %v", estadoRetomado.Estado)
	}

	// Processar um novo evento com o estado retomado.
	t1 := t0.Add(10 * time.Millisecond)
	ev2 := criarEvento("EVT002", mensagens.EventoLibertacao, t1)
	ev2.EspacoID = "CAIS-01"

	estadoAtualRetomado := EstadoAtual{
		Estado:         estadoRetomado.Estado,
		UltimoEventoID: estadoRetomado.UltimoEventoID,
	}
	if estadoRetomado.UltimoEventoEm != nil {
		t := time.Unix(0, *estadoRetomado.UltimoEventoEm).UTC()
		estadoAtualRetomado.UltimoEventoEm = &t
	}

	decisao2 := Decidir(mensagens.EspacoCais, estadoAtualRetomado, parque, ev2)

	if !decisao2.Aplicado || *decisao2.EstadoNovo != mensagens.EspacoLivre {
		t.Fatalf("esperava LIVRE após retoma, obtive %v", decisao2.EstadoNovo)
	}
}

// ptrInt64 retorna um ponteiro para um int64.
func ptrInt64(i int64) *int64 { return &i }
