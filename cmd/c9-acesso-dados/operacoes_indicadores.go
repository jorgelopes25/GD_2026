package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C6 sobre o esquema indicadores.
func init() {
	registar(Operacao{Nome: "indicadores.gravar_anomalia", Esquemas: []string{"indicadores"}, Executar: gravarAnomalia})
	registar(Operacao{Nome: "indicadores.listar_anomalias", Esquemas: []string{"indicadores"}, SoLeitura: true, Executar: listarAnomalias})
	registar(Operacao{Nome: "indicadores.gravar_indicadores", Esquemas: []string{"indicadores"}, Executar: gravarIndicadores})
}

// gravarAnomalia guarda uma anomalia. anomalia_uid é único: a reentrega da mesma anomalia bate na chave e o
// executor responde DUPLICADO, sem criar outra linha.
func gravarAnomalia(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.GravarAnomaliaParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.AnomaliaUID == "" || len(p.AnomaliaUID) > 64 || p.Motivo == "" || utf8.RuneCountInString(p.Motivo) > 255 ||
		len(p.Origem) > 30 || p.DetetadoEm.IsZero() || !textoOpcionalAte(p.EventoID, 64) ||
		!textoOpcionalAte(p.FonteID, 64) || !textoOpcionalAte(p.EspacoID, 64) {
		return nil, ErrValidacao
	}
	var payload any
	if len(p.PayloadOriginal) > 0 && string(p.PayloadOriginal) != "null" {
		if !json.Valid(p.PayloadOriginal) {
			return nil, ErrValidacao
		}
		payload = string(p.PayloadOriginal)
	}
	var origem any
	if p.Origem != "" {
		origem = p.Origem
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO indicadores.anomalia_evento
		   (anomalia_uid, evento_id, fonte_id, espaco_id, origem, payload_original, motivo, detetado_em)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.AnomaliaUID, p.EventoID, p.FonteID, p.EspacoID, origem, payload, p.Motivo, p.DetetadoEm.UTC()); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

func textoOpcionalAte(s *string, max int) bool {
	return s == nil || len(*s) <= max
}

// listarAnomalias devolve as anomalias mais recentes primeiro. Os filtros são opcionais e a consulta é fixa:
// cada filtro ausente passa NULL e a sua condição fica verdadeira. Desde e até são inclusivos.
func listarAnomalias(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ListarAnomaliasParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.Limite == 0 {
		p.Limite = acessobd.LimiteAnomaliasOmissao
	}
	if p.Limite < 0 || p.Limite > acessobd.LimiteAnomaliasMaximo {
		return nil, ErrValidacao
	}
	if p.Desde != nil && p.Ate != nil && p.Ate.Before(*p.Desde) {
		return nil, ErrValidacao
	}
	var fonte, motivo, motivoPrefixo, desde, ate any
	if p.FonteID != nil {
		fonte = *p.FonteID
	}
	if p.Motivo != nil {
		if !mensagens.MotivoAnomalia(*p.Motivo).Valido() {
			return nil, ErrValidacao
		}
		// Na tabela, motivo é "<MOTIVO>: <detalhe>" (ou só "<MOTIVO>"). O "_" dos códigos é curinga no LIKE.
		motivo = *p.Motivo
		motivoPrefixo = strings.ReplaceAll(*p.Motivo, "_", `\_`) + ":%"
	}
	if p.Desde != nil {
		desde = p.Desde.UTC()
	}
	if p.Ate != nil {
		ate = p.Ate.UTC()
	}
	linhas, err := tx.QueryContext(ctx,
		`SELECT anomalia_uid, evento_id, fonte_id, espaco_id, origem, motivo, payload_original, detetado_em
		   FROM indicadores.anomalia_evento
		  WHERE (? IS NULL OR fonte_id = ?)
		    AND (? IS NULL OR motivo = ? OR motivo LIKE ?)
		    AND (? IS NULL OR detetado_em >= ?)
		    AND (? IS NULL OR detetado_em <= ?)
		  ORDER BY detetado_em DESC, anomalia_id DESC
		  LIMIT ?`,
		fonte, fonte, motivo, motivo, motivoPrefixo, desde, desde, ate, ate, p.Limite)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []acessobd.AnomaliaRegistada{}
	for linhas.Next() {
		var a acessobd.AnomaliaRegistada
		var uid, evento, fonteID, espaco, origem sql.NullString
		var payload []byte
		if err := linhas.Scan(&uid, &evento, &fonteID, &espaco, &origem, &a.Motivo, &payload, &a.DetetadoEm); err != nil {
			return nil, err
		}
		a.AnomaliaUID, a.EventoID, a.FonteID = textoNulo(uid), textoNulo(evento), textoNulo(fonteID)
		a.EspacoID, a.Origem = textoNulo(espaco), textoNulo(origem)
		if len(payload) > 0 {
			a.PayloadOriginal = json.RawMessage(payload)
		}
		out = append(out, a)
	}
	return out, linhas.Err()
}

func textoNulo(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// gravarIndicadores guarda um lote de indicadores numa transação. A chave uq_indicador (nome, ambito,
// periodo_fim) faz de uma repetição do ciclo uma atualização da mesma linha.
func gravarIndicadores(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.GravarIndicadoresParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if len(p.Indicadores) == 0 || len(p.Indicadores) > acessobd.MaxIndicadoresLote {
		return nil, ErrValidacao
	}
	for _, i := range p.Indicadores {
		if i.Validar() != nil || len(i.Nome) > 60 || len(i.Ambito) > 80 || i.Unidade == "" || len(i.Unidade) > 20 ||
			math.IsNaN(i.Valor) || math.IsInf(i.Valor, 0) || math.Abs(i.Valor) >= 1e10 || i.PeriodoFim.Before(i.PeriodoInicio) {
			return nil, ErrValidacao
		}
	}
	for _, i := range p.Indicadores {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO indicadores.indicador_utilizacao
			   (nome, ambito, valor, unidade, periodo_inicio, periodo_fim, calculado_em)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE valor = VALUES(valor), unidade = VALUES(unidade),
			   periodo_inicio = VALUES(periodo_inicio), calculado_em = VALUES(calculado_em)`,
			i.Nome, i.Ambito, i.Valor, i.Unidade, i.PeriodoInicio.UTC(), i.PeriodoFim.UTC(), i.CalculadoEm.UTC()); err != nil {
			return nil, err
		}
	}
	return map[string]any{"gravados": len(p.Indicadores)}, nil
}
