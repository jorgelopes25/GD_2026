package mensagens

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// lerTestdata lê um ficheiro de testdata/.
func lerTestdata(t *testing.T, ficheiro string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", ficheiro))
	if err != nil {
		t.Fatalf("ler %s: %v", ficheiro, err)
	}
	return b
}

// idaVolta serializa, desserializa e serializa de novo: os dois JSON têm de ser iguais.
func idaVolta[T any](t *testing.T, v T) {
	t.Helper()
	b1, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("serializar: %v", err)
	}
	var copia T
	if err := json.Unmarshal(b1, &copia); err != nil {
		t.Fatalf("desserializar %s: %v", b1, err)
	}
	b2, err := json.Marshal(copia)
	if err != nil {
		t.Fatalf("serializar a cópia: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Errorf("ida e volta alterou o JSON:\n antes: %s\n depois: %s", b1, b2)
	}
}

// exemploValido lê um exemplo, confirma que é válido e faz a ida e volta.
func exemploValido[T any, P interface {
	*T
	Validar() error
}](t *testing.T, ficheiro string) {
	t.Helper()
	var v T
	if err := json.Unmarshal(lerTestdata(t, ficheiro), P(&v)); err != nil {
		t.Fatalf("%s: desserializar: %v", ficheiro, err)
	}
	if err := P(&v).Validar(); err != nil {
		t.Fatalf("%s deveria ser válido: %v", ficheiro, err)
	}
	idaVolta(t, v)
}

func TestExemplosValidosDeCadaTipo(t *testing.T) {
	exemploValido[EventoFisico](t, "evento_valido.json")
	exemploValido[EventoValidado](t, "evento_validado.json")
	exemploValido[Anomalia](t, "anomalia.json")
	exemploValido[Escala](t, "escala.json")
	exemploValido[EstadoEspacoMsg](t, "estado_espaco.json")
	exemploValido[EstadoParqueMsg](t, "estado_parque.json")
	exemploValido[Previsao](t, "previsao.json")
	exemploValido[EventoAlocacao](t, "evento_alocacao.json")
	exemploValido[Alerta](t, "alerta.json")
	exemploValido[Indicador](t, "indicador.json")
	exemploValido[ComandoGestor](t, "comando_gestor.json")
	exemploValido[RespostaGestor](t, "resposta_gestor.json")
	exemploValido[PedidoBD](t, "pedido_bd.json")
	exemploValido[RespostaBD](t, "resposta_bd.json")
	exemploValido[ComandoAtuacao](t, "comando_atuacao.json")
	exemploValido[ConfirmacaoAtuacao](t, "confirmacao_atuacao.json")
	exemploValido[ResultadoSimulacao](t, "resultado_simulacao.json")
}

func TestElementosDeConfiguracaoLemOsDadosDoTipoCerto(t *testing.T) {
	var espaco, parque, fonte, atuador ElementoConfiguracao
	json.Unmarshal(lerTestdata(t, "elemento_espaco.json"), &espaco)
	json.Unmarshal(lerTestdata(t, "elemento_parque.json"), &parque)
	json.Unmarshal(lerTestdata(t, "elemento_fonte.json"), &fonte)
	json.Unmarshal(lerTestdata(t, "elemento_atuador.json"), &atuador)

	for _, e := range []ElementoConfiguracao{espaco, parque, fonte, atuador} {
		if err := e.Validar(); err != nil {
			t.Errorf("elemento %s deveria ser válido: %v", e.ID, err)
		}
		idaVolta(t, e)
	}
	if d, err := espaco.Espaco(); err != nil || d.EspacoID != "CAIS03" || d.Capacidade != 1 {
		t.Errorf("Espaco() = %+v, %v", d, err)
	}
	if d, err := parque.Parque(); err != nil || d.CapacidadeViaturas != 12 {
		t.Errorf("Parque() = %+v, %v", d, err)
	}
	if d, err := fonte.Fonte(); err != nil || d.TipoFonte != FonteSensorVaga {
		t.Errorf("Fonte() = %+v, %v", d, err)
	}
	if d, err := atuador.Atuador(); err != nil || d.Tipo != AtuadorSinalizacao {
		t.Errorf("Atuador() = %+v, %v", d, err)
	}
	if _, err := parque.Espaco(); err == nil {
		t.Error("Espaco() aceitou um elemento do tipo PARQUE")
	}
}

func TestElementoConfiguracaoSemDadosEFalhaAoLer(t *testing.T) {
	e := ElementoConfiguracao{Tipo: ElementoEspaco, ID: "CAIS03", Versao: 2, Removido: true}
	if _, err := e.Espaco(); err == nil {
		t.Error("Espaco() aceitou um elemento sem dados")
	}
}

func TestAtuadorSoAceitaSinalizacao(t *testing.T) {
	a := Atuador{AtuadorID: "CANCELA-1", Tipo: "BARREIRA", EspacoID: "ACESSO-N", Ativo: true}
	err := a.Validar()
	var erro *ErroValidacao
	if !errors.As(err, &erro) || erro.Motivo != MotivoValorInvalido || erro.Campo != "tipo" {
		t.Fatalf("Atuador com tipo BARREIRA: erro = %v, esperado VALOR_INVALIDO no campo tipo (RNF12)", err)
	}
}

func TestEventoFisicoDevolveOMotivoCerto(t *testing.T) {
	casos := []struct {
		nome     string
		ficheiro string
		motivo   MotivoAnomalia
		campo    string
	}{
		{"espaço em falta", "evento_sem_espaco.json", MotivoCampoEmFalta, "espaco_id"},
		{"tipo de evento inválido", "evento_tipo_invalido.json", MotivoValorInvalido, "tipo_evento"},
		{"estado incoerente com OCUPACAO", "evento_estado_incoerente.json", MotivoValorInvalido, "estado"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var ev EventoFisico
			if err := json.Unmarshal(lerTestdata(t, c.ficheiro), &ev); err != nil {
				t.Fatalf("desserializar: %v", err)
			}
			err := ev.Validar()
			var erro *ErroValidacao
			if !errors.As(err, &erro) {
				t.Fatalf("erro = %v; esperado *ErroValidacao", err)
			}
			if erro.Motivo != c.motivo || erro.Campo != c.campo {
				t.Errorf("motivo=%s campo=%s; esperado motivo=%s campo=%s", erro.Motivo, erro.Campo, c.motivo, c.campo)
			}
		})
	}
}

func TestCoerenciaDeEstadoComTipoDeEvento(t *testing.T) {
	agora := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	base := func(tipo TipoEvento, estado EstadoEspaco) EventoFisico {
		return EventoFisico{EventoID: "EV-1", FonteID: "SENSOR-CAIS01", EspacoID: "CAIS01",
			TipoEvento: tipo, Estado: estado, Timestamp: agora}
	}
	casos := []struct {
		nome   string
		ev     EventoFisico
		valido bool
	}{
		{"OCUPACAO com OCUPADO", base(EventoOcupacao, EspacoOcupado), true},
		{"LIBERTACAO com LIVRE", base(EventoLibertacao, EspacoLivre), true},
		{"OCUPACAO sem estado (o C1 preenche)", base(EventoOcupacao, ""), true},
		{"ENTRADA sem estado", base(EventoEntrada, ""), true},
		{"ENTRADA com estado", base(EventoEntrada, EspacoOcupado), false},
		{"SAIDA com estado", base(EventoSaida, EspacoLivre), false},
		{"LIBERTACAO com OCUPADO", base(EventoLibertacao, EspacoOcupado), false},
		{"estado fora do enum", base(EventoOcupacao, "PARCIAL"), false},
	}
	for _, c := range casos {
		err := c.ev.Validar()
		if (err == nil) != c.valido {
			t.Errorf("%s: erro = %v, válido esperado = %v", c.nome, err, c.valido)
		}
	}
}

func TestEventoFisicoSemTimestampFalhaComCampoEmFalta(t *testing.T) {
	ev := EventoFisico{EventoID: "EV-1", FonteID: "F", EspacoID: "CAIS01", TipoEvento: EventoEntrada}
	var erro *ErroValidacao
	if err := ev.Validar(); !errors.As(err, &erro) || erro.Motivo != MotivoCampoEmFalta || erro.Campo != "timestamp" {
		t.Errorf("erro = %v; esperado CAMPO_EM_FALTA em timestamp", err)
	}
}

func TestEventoValidadoExigeOsInstantesDoC1(t *testing.T) {
	var ev EventoValidado
	json.Unmarshal(lerTestdata(t, "evento_validado.json"), &ev)
	ev.RecebidoEm = time.Time{}
	var erro *ErroValidacao
	if err := ev.Validar(); !errors.As(err, &erro) || erro.Campo != "recebido_em" {
		t.Errorf("erro = %v; esperado campo recebido_em em falta", err)
	}
}

func TestRespostaGestorNaoAceitaDuplicado(t *testing.T) {
	r := RespostaGestor{Sucesso: false, Codigo: CodigoDuplicado}
	if err := r.Validar(); err == nil {
		t.Error("RespostaGestor aceitou DUPLICADO, que só existe no acesso a dados")
	}
	rb := RespostaBD{PedidoID: "P1", Sucesso: false, Codigo: CodigoDuplicado}
	if err := rb.Validar(); err != nil {
		t.Errorf("RespostaBD deveria aceitar DUPLICADO: %v", err)
	}
}

func TestPayloadsRejeitamJSONInvalidoEmParametros(t *testing.T) {
	c := ComandoGestor{Comando: "topologia.criar", Utilizador: "g", Parametros: json.RawMessage(`{ruim`)}
	if err := c.Validar(); err == nil {
		t.Error("ComandoGestor aceitou parâmetros que não são JSON")
	}
}
