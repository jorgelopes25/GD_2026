package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// ConfigValidacao são os limites temporais e o relógio da validação.
type ConfigValidacao struct {
	ToleranciaFuturo time.Duration // timestamp até este tempo à frente de recebido_em é aceite
	IdadeMaxima      time.Duration // timestamp mais antigo que isto (face a recebido_em) é rejeitado
	Rel              relogio.Relogio
}

// origemC1 é o valor do campo origem nas anomalias que o C1 produz.
const origemC1 = "c1-aquisicao"

// tamanhoMaxId é o comprimento máximo dos identificadores (evento_id, fonte_id, espaco_id).
const tamanhoMaxId = 64

// idPermitido: letras, dígitos e _ . : -
var idPermitido = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

// Validar aplica as nove regras da T12, pela ordem, e para na primeira que falha. Devolve o evento validado
// ou a anomalia com o motivo. Função pura: depende só do inventário, dos limites e do relógio.
func Validar(bruto []byte, recebidoEm time.Time, inv *Inventario, cfg ConfigValidacao) (*mensagens.EventoValidado, *mensagens.Anomalia) {
	agora := cfg.Rel.Agora()

	// 1. JSON válido para EventoFisico.
	var ef mensagens.EventoFisico
	if err := json.Unmarshal(bruto, &ef); err != nil {
		return nil, anomalia(mensagens.MotivoJSONInvalido, "JSON inválido: "+err.Error(), bruto, nil, agora)
	}

	// 2. Campos obrigatórios, enums e coerência tipo/estado.
	if err := ef.Validar(); err != nil {
		var erro *mensagens.ErroValidacao
		if errors.As(err, &erro) {
			return nil, anomalia(erro.Motivo, detalheCampo(erro), bruto, &ef, agora)
		}
		return nil, anomalia(mensagens.MotivoValorInvalido, err.Error(), bruto, &ef, agora)
	}

	// 3. Identificadores curtos e com caracteres seguros.
	for _, id := range []struct{ campo, valor string }{{"evento_id", ef.EventoID}, {"fonte_id", ef.FonteID}, {"espaco_id", ef.EspacoID}} {
		if len(id.valor) > tamanhoMaxId || !idPermitido.MatchString(id.valor) {
			return nil, anomalia(mensagens.MotivoValorInvalido, "valor inválido: "+id.campo, bruto, &ef, agora)
		}
	}

	// 4 e 5. Tempo: nem demasiado à frente, nem demasiado para trás.
	ts := ef.Timestamp
	if ts.After(recebidoEm.Add(cfg.ToleranciaFuturo)) {
		return nil, anomalia(mensagens.MotivoTimestampFuturo,
			fmt.Sprintf("timestamp %s posterior a recebido_em + %s", ts.Format(time.RFC3339Nano), cfg.ToleranciaFuturo), bruto, &ef, agora)
	}
	if ts.Before(recebidoEm.Add(-cfg.IdadeMaxima)) {
		return nil, anomalia(mensagens.MotivoTimestampAntigo,
			fmt.Sprintf("timestamp %s anterior a recebido_em - %s", ts.Format(time.RFC3339Nano), cfg.IdadeMaxima), bruto, &ef, agora)
	}

	// 6 a 9: a fonte é conhecida, está ativa, está no espaço certo, e o tipo de evento é o que ela produz.
	fonte, ok := inv.Fonte(ef.FonteID)
	if !ok {
		return nil, anomalia(mensagens.MotivoSensorDesconhecido, "fonte "+ef.FonteID+" não está no inventário", bruto, &ef, agora)
	}
	if !fonte.Ativa {
		return nil, anomalia(mensagens.MotivoFonteInativa, "fonte "+ef.FonteID+" está desativada", bruto, &ef, agora)
	}
	if fonte.EspacoID != ef.EspacoID {
		return nil, anomalia(mensagens.MotivoEspacoIncoerente,
			fmt.Sprintf("fonte %s pertence a %s, não a %s", ef.FonteID, fonte.EspacoID, ef.EspacoID), bruto, &ef, agora)
	}
	if !tipoCompativel(fonte.TipoFonte, ef.TipoEvento) {
		return nil, anomalia(mensagens.MotivoTipoIncompativel,
			fmt.Sprintf("fonte %s do tipo %s não produz %s", ef.FonteID, fonte.TipoFonte, ef.TipoEvento), bruto, &ef, agora)
	}

	// Estado vazio: preenche-se a partir do tipo de evento.
	if ef.Estado == "" {
		switch ef.TipoEvento {
		case mensagens.EventoOcupacao:
			ef.Estado = mensagens.EspacoOcupado
		case mensagens.EventoLibertacao:
			ef.Estado = mensagens.EspacoLivre
		}
	}
	return &mensagens.EventoValidado{EventoFisico: ef, RecebidoEm: recebidoEm, ValidadoEm: agora}, nil
}

// tipoCompativel diz se a fonte pode produzir o tipo de evento (sensores de vaga: ocupação e libertação;
// cancelas e GPS: entrada e saída).
func tipoCompativel(tipo mensagens.TipoFonte, evento mensagens.TipoEvento) bool {
	switch tipo {
	case mensagens.FonteSensorVaga:
		return evento == mensagens.EventoOcupacao || evento == mensagens.EventoLibertacao
	case mensagens.FonteCancela, mensagens.FonteGPS:
		return evento == mensagens.EventoEntrada || evento == mensagens.EventoSaida
	}
	return false
}

// detalheCampo diz em português o que falhou, com o campo.
func detalheCampo(e *mensagens.ErroValidacao) string {
	if e.Motivo == mensagens.MotivoCampoEmFalta {
		return "campo em falta: " + e.Campo
	}
	return "valor inválido: " + e.Campo
}

// anomalia monta a anomalia de um evento rejeitado. Leva os identificadores que se conseguiram extrair.
func anomalia(motivo mensagens.MotivoAnomalia, detalhe string, bruto []byte, ef *mensagens.EventoFisico, agora time.Time) *mensagens.Anomalia {
	a := &mensagens.Anomalia{
		AnomaliaID:      mensagens.NovoID(agora),
		Motivo:          motivo,
		Detalhe:         detalhe,
		Origem:          origemC1,
		PayloadOriginal: payloadOriginal(bruto),
		DetetadoEm:      agora,
	}
	if ef != nil {
		a.EventoID = textoOuNulo(ef.EventoID)
		a.FonteID = textoOuNulo(ef.FonteID)
		a.EspacoID = textoOuNulo(ef.EspacoID)
	}
	return a
}

// textoOuNulo devolve um ponteiro para o texto, ou nil se estiver vazio.
func textoOuNulo(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// payloadOriginal guarda o corpo como chegou, se for JSON válido; senão, como string JSON.
func payloadOriginal(bruto []byte) json.RawMessage {
	if json.Valid(bruto) {
		return bruto
	}
	s, _ := json.Marshal(string(bruto)) // uma string serializa-se sempre
	return s
}

// Validador é o filtro de validação: aplica Validar a cada item e conta os resultados.
type Validador struct {
	Inventario *Inventario
	Config     ConfigValidacao
	Reg        *metricas.Registo
}

func (v *Validador) Nome() string { return "validador" }

func (v *Validador) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia) {
	for {
		it, ok := recebe(ctx, entrada)
		if !ok {
			return
		}
		ev, an := Validar(it.Bruto, it.RecebidoEm, v.Inventario, v.Config)
		if an != nil {
			v.Reg.Contador("rejeitados_" + strings.ToLower(string(an.Motivo))).Inc()
			select {
			case <-ctx.Done():
				return
			case anomalias <- *an:
			}
			continue
		}
		v.Reg.Contador("validos").Inc()
		it.Evento = ev
		if !enviarItem(ctx, saida, it) {
			return
		}
	}
}
