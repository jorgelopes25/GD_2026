//go:build integracao

package integracao

import (
	"slices"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Um teste por linha da Tabela 4.5. Cada teste usa IDs com o seu prefixo e espaços só seus:
//
//	LUG010 válido · LUG011 duplicado · LUG012/LUG013 inválidos · LUG014 sensor desconhecido · LUG015 fora de
//	sequência · LUG020 fonte indisponível · CAIS07 fim da reserva com presença · ACESSO-N/S capacidade do parque
//
// Os efeitos leem-se pela API do C0 (como o Gestor); as contagens internas, por SQL só de leitura.

// agora devolve um instante ligeiramente no passado: o C1 recusa timestamps mais de 2 s à frente da receção.
func agora() time.Time { return time.Now().UTC().Add(-500 * time.Millisecond) }

func TestEventoValido(t *testing.T) {
	amb.garantirLivre(t, "LUG010")
	id := amb.novoID("T45VAL")
	amb.enviar(t, eventoSensor(id, "SENSOR-LUG010", "LUG010", mensagens.EventoOcupacao, agora()))
	esperarAte(t, 20*time.Second, "LUG010 OCUPADO pelo evento "+id, func() bool {
		return amb.espacoCom(t, "LUG010", mensagens.EspacoOcupado, id)
	})
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ? AND aplicado", id); n != 1 {
		t.Errorf("evento_processado aplicado para %s: %d linhas, esperava 1", id, n)
	}
}

func TestEventoDuplicado(t *testing.T) {
	amb.garantirLivre(t, "LUG011")
	id := amb.novoID("T45DUP")
	ev := eventoSensor(id, "SENSOR-LUG011", "LUG011", mensagens.EventoOcupacao, agora())
	for range 3 {
		amb.enviar(t, ev)
	}
	esperarAte(t, 20*time.Second, "LUG011 OCUPADO pelo evento "+id, func() bool {
		return amb.espacoCom(t, "LUG011", mensagens.EspacoOcupado, id)
	})
	esperarAte(t, 20*time.Second, "anomalia DUPLICADO do evento "+id, func() bool {
		return slices.Contains(amb.anomaliasDoEvento(t, "SENSOR-LUG011", id), mensagens.MotivoDuplicado)
	})
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ?", id); n != 1 {
		t.Errorf("evento_processado para %s: %d linhas, esperava 1", id, n)
	}
	t.Logf("anomalias do evento: %v", amb.anomaliasDoEvento(t, "SENSOR-LUG011", id))
}

func TestEventoInvalido(t *testing.T) {
	antes12, _ := amb.espaco(t, "LUG012")
	antes13, _ := amb.espaco(t, "LUG013")
	ts := agora()

	semEspaco := amb.novoID("T45INV")
	tipoInvalido := amb.novoID("T45INV")
	futuro := amb.novoID("T45INV")
	incoerente := amb.novoID("T45INV")
	casos := map[string]mensagens.MotivoAnomalia{
		semEspaco:    mensagens.MotivoCampoEmFalta,
		tipoInvalido: mensagens.MotivoValorInvalido,
		futuro:       mensagens.MotivoTimestampFuturo,
		incoerente:   mensagens.MotivoEspacoIncoerente,
	}

	e1 := eventoSensor(semEspaco, "SENSOR-LUG012", "LUG012", mensagens.EventoOcupacao, ts)
	delete(e1, "espaco_id")
	e2 := eventoSensor(tipoInvalido, "SENSOR-LUG012", "LUG012", mensagens.EventoOcupacao, ts)
	e2["tipo_evento"] = "TELETRANSPORTE"
	e3 := eventoSensor(futuro, "SENSOR-LUG012", "LUG012", mensagens.EventoOcupacao, time.Now().Add(5*time.Minute))
	e4 := eventoSensor(incoerente, "SENSOR-LUG012", "LUG013", mensagens.EventoOcupacao, ts) // a fonte é do LUG012
	amb.enviar(t, e1, e2, e3, e4)

	esperarAte(t, 20*time.Second, "4 anomalias com os motivos certos", func() bool {
		for id, motivo := range casos {
			if !slices.Contains(amb.anomaliasDoEvento(t, "SENSOR-LUG012", id), motivo) {
				return false
			}
		}
		return true
	})
	for id := range casos {
		if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ?", id); n != 0 {
			t.Errorf("o evento inválido %s chegou ao C2 (%d linhas em evento_processado)", id, n)
		}
	}
	depois12, _ := amb.espaco(t, "LUG012")
	depois13, _ := amb.espaco(t, "LUG013")
	if depois12.Estado != antes12.Estado || ultimoEvento(depois12) != ultimoEvento(antes12) {
		t.Errorf("LUG012 mudou: antes %s/%s, depois %s/%s", antes12.Estado, ultimoEvento(antes12), depois12.Estado, ultimoEvento(depois12))
	}
	if depois13.Estado != antes13.Estado || ultimoEvento(depois13) != ultimoEvento(antes13) {
		t.Errorf("LUG013 mudou: antes %s/%s, depois %s/%s", antes13.Estado, ultimoEvento(antes13), depois13.Estado, ultimoEvento(depois13))
	}
}

func TestSensorDesconhecido(t *testing.T) {
	antes, _ := amb.espaco(t, "LUG014")
	id := amb.novoID("T45SDE")
	amb.enviar(t, eventoSensor(id, "SENSOR-X", "LUG014", mensagens.EventoOcupacao, agora()))
	esperarAte(t, 20*time.Second, "anomalia SENSOR_DESCONHECIDO do evento "+id, func() bool {
		return slices.Contains(amb.anomaliasDoEvento(t, "SENSOR-X", id), mensagens.MotivoSensorDesconhecido)
	})
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ?", id); n != 0 {
		t.Errorf("o evento de um sensor desconhecido chegou ao C2 (%d linhas)", n)
	}
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.estado_espaco WHERE ultimo_evento_id = ?", id); n != 0 {
		t.Errorf("o evento de um sensor desconhecido alterou %d espaço(s)", n)
	}
	depois, _ := amb.espaco(t, "LUG014")
	if depois.Estado != antes.Estado || ultimoEvento(depois) != ultimoEvento(antes) {
		t.Errorf("LUG014 mudou: antes %s/%s, depois %s/%s", antes.Estado, ultimoEvento(antes), depois.Estado, ultimoEvento(depois))
	}
}

func TestForaDeSequencia(t *testing.T) {
	amb.garantirLivre(t, "LUG015")
	base := agora().Add(-5 * time.Second)
	t3 := amb.novoID("T45SEQ")
	t1 := amb.novoID("T45SEQ")

	// t=3 primeiro; só depois de publicado (passada a janela de reordenação do C1) chega o t=1, já atrasado.
	amb.enviar(t, eventoSensor(t3, "SENSOR-LUG015", "LUG015", mensagens.EventoOcupacao, base.Add(3*time.Second)))
	esperarAte(t, 20*time.Second, "LUG015 OCUPADO pelo evento t=3", func() bool {
		return amb.espacoCom(t, "LUG015", mensagens.EspacoOcupado, t3)
	})
	amb.enviar(t, eventoSensor(t1, "SENSOR-LUG015", "LUG015", mensagens.EventoLibertacao, base.Add(1*time.Second)))
	esperarAte(t, 20*time.Second, "anomalia FORA_DE_SEQUENCIA do evento t=1", func() bool {
		return slices.Contains(amb.anomaliasDoEvento(t, "SENSOR-LUG015", t1), mensagens.MotivoForaDeSequencia)
	})
	if !amb.espacoCom(t, "LUG015", mensagens.EspacoOcupado, t3) {
		e, _ := amb.espaco(t, "LUG015")
		t.Errorf("LUG015 devia ficar OCUPADO pelo t=3; está %s pelo %s", e.Estado, ultimoEvento(e))
	}
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ? AND aplicado", t1); n != 0 {
		t.Errorf("o evento atrasado foi aplicado")
	}
}

// TestFonteIndisponivel depende do LIMIARES_SYNC curto do Compose de teste (SENSOR_VAGA=45s/90s).
func TestFonteIndisponivel(t *testing.T) {
	amb.garantirLivre(t, "LUG020")
	inicio := time.Now()
	id := amb.novoID("T45IND")
	amb.enviar(t, eventoSensor(id, "SENSOR-LUG020", "LUG020", mensagens.EventoOcupacao, agora()))
	esperarAte(t, 20*time.Second, "LUG020 OCUPADO e SINCRONIZADO", func() bool {
		e, ok := amb.espaco(t, "LUG020")
		return ok && e.Estado == mensagens.EspacoOcupado && ultimoEvento(e) == id && e.SyncStatus == mensagens.SincSincronizado
	})
	// A partir daqui o LUG020 não envia mais nada (não há simulador nem heartbeats).
	esperarAte(t, 90*time.Second, "LUG020 DESATUALIZADO com o último estado válido", func() bool {
		e, _ := amb.espaco(t, "LUG020")
		return e.SyncStatus == mensagens.SincDesatualizado && e.Estado == mensagens.EspacoOcupado && ultimoEvento(e) == id
	})
	esperarAte(t, 90*time.Second, "LUG020 INDISPONIVEL com o último estado válido", func() bool {
		e, _ := amb.espaco(t, "LUG020")
		return e.SyncStatus == mensagens.SincIndisponivel && e.Estado == mensagens.EspacoOcupado && ultimoEvento(e) == id
	})
	esperarAte(t, 30*time.Second, "alerta FONTE_INDISPONIVEL ativo para o LUG020", func() bool {
		for _, al := range amb.alertas(t) {
			if al.RegraID == "FONTE_INDISPONIVEL" && al.Referencia == "ESPACO:LUG020" &&
				al.Estado == mensagens.AlertaAtivo && !al.EmitidoEm.Before(inicio.Add(-time.Second)) {
				return true
			}
		}
		return false
	})
}

func TestFimReservaComPresenca(t *testing.T) {
	const cais = "CAIS07"
	amb.garantirLivre(t, cais)
	servico := amb.novoID("T45FIM")
	preferido := cais
	chegada := time.Now().UTC().Add(30 * time.Second).Truncate(time.Millisecond)
	amb.publicarEscala(t, mensagens.Escala{
		ServicoID: servico, TipoViatura: mensagens.ViaturaUrbano, ComprimentoM: 12, EspacoPreferido: &preferido,
		ChegadaPrevista: chegada, PartidaPrevista: chegada.Add(60 * time.Second), RecebidaEm: time.Now().UTC(),
	})
	var at mensagens.Atribuicao
	esperarAte(t, 45*time.Second, "atribuição ATIVA de "+servico+" no "+cais, func() bool {
		var ok bool
		at, ok = amb.atribuicaoEm(t, servico, mensagens.AtribuicaoAtiva)
		return ok
	})
	if at.EspacoID != cais {
		t.Fatalf("%s ficou no %s, esperava o %s", servico, at.EspacoID, cais)
	}

	ocupacao := amb.novoID("T45FIM")
	amb.enviar(t, eventoSensor(ocupacao, "SENSOR-"+cais, cais, mensagens.EventoOcupacao, agora()))
	t.Cleanup(func() { // deixar o cais livre para o cenário de demonstração
		libertacao := amb.novoID("T45FIM")
		amb.enviar(t, eventoSensor(libertacao, "SENSOR-"+cais, cais, mensagens.EventoLibertacao, agora()))
		esperarAte(t, 20*time.Second, cais+" livre outra vez", func() bool {
			return amb.espacoCom(t, cais, mensagens.EspacoLivre, libertacao)
		})
	})
	esperarAte(t, 30*time.Second, "atribuição EM_CURSO depois da ocupação", func() bool {
		_, ok := amb.atribuicaoEm(t, servico, mensagens.AtribuicaoEmCurso)
		return ok
	})
	// A partida prevista é chegada+60 s e o C4 vê o prazo no ciclo seguinte (PERIODO_ALOCACAO=15s).
	esperarAte(t, 2*time.Minute, "atribuição TERMINADA com FIM_RESERVA_COM_PRESENCA", func() bool {
		a, ok := amb.atribuicaoEm(t, servico, mensagens.AtribuicaoTerminada)
		return ok && a.Motivo == "FIM_RESERVA_COM_PRESENCA"
	})
	if !amb.espacoCom(t, cais, mensagens.EspacoOcupado, ocupacao) {
		e, _ := amb.espaco(t, cais)
		t.Errorf("%s devia continuar OCUPADO (o C4 não muda o estado físico); está %s", cais, e.Estado)
	}
}

func TestCapacidadeParque(t *testing.T) {
	const parque = "CCTB"
	ocupados, capacidade := ocupacaoParque(t, parque)
	t.Logf("parque %s: %d de %d", parque, ocupados, capacidade)

	// Entradas até encher e uma a mais. Instantes crescentes, para o C1 não as reordenar nem as achar atrasadas.
	n := capacidade - ocupados + 1
	base := agora().Add(-time.Duration(n) * time.Millisecond)
	entradas := make([]evento, n)
	for i := range entradas {
		entradas[i] = eventoCancela(amb.novoID("T45CAP"), "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada,
			base.Add(time.Duration(i)*time.Millisecond))
	}
	ultima := entradas[n-1]["evento_id"].(string)
	amb.enviar(t, entradas...)
	t.Cleanup(func() { // devolver o parque à ocupação inicial
		saidas := make([]evento, capacidade-ocupados)
		base := agora().Add(-time.Duration(len(saidas)) * time.Millisecond)
		for i := range saidas {
			saidas[i] = eventoCancela(amb.novoID("T45CAP"), "CANCELA-S", "ACESSO-S", mensagens.EventoSaida,
				base.Add(time.Duration(i)*time.Millisecond))
		}
		if len(saidas) > 0 {
			amb.enviar(t, saidas...)
		}
		esperarAte(t, 20*time.Second, "parque de volta à ocupação inicial", func() bool {
			p, ok := amb.parque(t, parque)
			return ok && p.Ocupados == ocupados
		})
	})

	esperarAte(t, 20*time.Second, "anomalia CAPACIDADE_EXCEDIDA da entrada a mais", func() bool {
		return slices.Contains(amb.anomaliasDoEvento(t, "CANCELA-N", ultima), mensagens.MotivoCapacidadeExcedida)
	})
	esperarAte(t, 20*time.Second, "ocupados == capacidade", func() bool {
		p, ok := amb.parque(t, parque)
		return ok && p.Ocupados == p.Capacidade && p.Capacidade == capacidade
	})
	if n := amb.contar(t, "SELECT COUNT(*) FROM estado_virtual.ocupacao_parque WHERE parque_id = ? AND ocupados > capacidade", parque); n != 0 {
		t.Errorf("a BD tem o parque acima da capacidade")
	}
}

// ocupacaoParque lê a ocupação atual do parque pelo C0 ou, se o C2 ainda não a publicou, pela BD.
func ocupacaoParque(t *testing.T, parque string) (ocupados, capacidade int) {
	t.Helper()
	if p, ok := amb.parque(t, parque); ok {
		return p.Ocupados, p.Capacidade
	}
	err := amb.bd.QueryRow("SELECT ocupados, capacidade FROM estado_virtual.ocupacao_parque WHERE parque_id = ?", parque).
		Scan(&ocupados, &capacidade)
	if err != nil {
		t.Fatalf("ocupação do parque %s (nem no C0 nem na BD): %v", parque, err)
	}
	return ocupados, capacidade
}
