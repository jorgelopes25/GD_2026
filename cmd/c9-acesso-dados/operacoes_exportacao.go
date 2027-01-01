package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações da exportação e da conservação (T34, C6). As consultas são paginadas por (instante, identificador):
// uma linha nova a meio da leitura não repete nem salta as outras.
func init() {
	registar(Operacao{Nome: "exportacao.consultar_movimentos", Esquemas: []string{"estado_virtual"}, SoLeitura: true, Executar: consultarMovimentos})
	registar(Operacao{Nome: "exportacao.consultar_indicadores", Esquemas: []string{"indicadores"}, SoLeitura: true, Executar: consultarIndicadores})
	registar(Operacao{Nome: "exportacao.consultar_anomalias", Esquemas: []string{"indicadores"}, SoLeitura: true, Executar: consultarAnomalias})
	registar(Operacao{Nome: "exportacao.registar", Esquemas: []string{"indicadores"}, Executar: registarExportacao})
	registar(Operacao{Nome: "exportacao.registar_descarga", Esquemas: []string{"indicadores"}, Executar: registarDescarga})
	registar(Operacao{Nome: "exportacao.anonimizar_antigos", Esquemas: []string{"estado_virtual", "alocacao"}, Executar: anonimizarAntigos})
}

// lerPagina valida o pedido de uma página e devolve os seis parâmetros comuns às três consultas. Sem cursor, começa
// em desde: a condição "depois do cursor" fica verdadeira com o NULL.
func lerPagina(params json.RawMessage, idNumerico bool) (acessobd.ConsultarExportacaoParams, []any, error) {
	var p acessobd.ConsultarExportacaoParams
	if err := lerParams(params, &p); err != nil {
		return p, nil, err
	}
	if p.Desde.IsZero() || p.Ate.Before(p.Desde) || p.Limite < 1 || p.Limite > acessobd.MaxLinhasPagina ||
		p.Ate.Sub(p.Desde) > acessobd.MaxDiasExportacao*24*time.Hour {
		return p, nil, ErrValidacao
	}
	inicio := p.Desde.UTC()
	var em, id any
	if p.Depois != nil {
		inicio = p.Depois.Em.UTC() // o índice salta logo para o cursor
		em, id = inicio, p.Depois.ID
		if idNumerico {
			n, err := strconv.ParseInt(p.Depois.ID, 10, 64)
			if err != nil {
				return p, nil, ErrValidacao
			}
			id = n
		}
	}
	return p, []any{inicio, p.Ate.UTC(), em, em, id, p.Limite}, nil
}

// pagina corre a consulta e monta a página. ler devolve a linha e o seu cursor.
func pagina[L any](ctx context.Context, tx *sql.Tx, limite int, consulta string, args []any, ler func(*sql.Rows) (L, acessobd.Cursor, error)) (any, error) {
	linhas, err := tx.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := acessobd.PaginaExportacao[L]{Linhas: []L{}}
	var ultimo acessobd.Cursor
	for linhas.Next() {
		l, c, err := ler(linhas)
		if err != nil {
			return nil, err
		}
		out.Linhas, ultimo = append(out.Linhas, l), c
	}
	if len(out.Linhas) == limite {
		out.Proximo = &ultimo
	}
	return out, linhas.Err()
}

func consultarMovimentos(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	p, args, err := lerPagina(params, false)
	if err != nil {
		return nil, err
	}
	return pagina(ctx, tx, p.Limite,
		`SELECT evento_id, fonte_id, espaco_id, viatura_id, tipo_evento, estado, ts_evento
		   FROM estado_virtual.evento_processado
		  WHERE ts_evento >= ? AND ts_evento <= ? AND (? IS NULL OR ts_evento > ? OR evento_id > ?)
		  ORDER BY ts_evento, evento_id
		  LIMIT ?`, args,
		func(r *sql.Rows) (acessobd.LinhaMovimento, acessobd.Cursor, error) {
			var l acessobd.LinhaMovimento
			var viatura, estado sql.NullString
			err := r.Scan(&l.EventoID, &l.FonteID, &l.EspacoID, &viatura, &l.TipoEvento, &estado, &l.TsEvento)
			l.ViaturaPseudonimo, l.Estado = textoNulo(viatura), textoNulo(estado)
			return l, acessobd.Cursor{Em: l.TsEvento, ID: l.EventoID}, err
		})
}

// consultarIndicadores filtra pelo fim do período: é o instante a que o valor se refere.
func consultarIndicadores(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	p, args, err := lerPagina(params, true)
	if err != nil {
		return nil, err
	}
	return pagina(ctx, tx, p.Limite,
		`SELECT indicador_id, nome, ambito, valor, unidade, periodo_inicio, periodo_fim
		   FROM indicadores.indicador_utilizacao
		  WHERE periodo_fim >= ? AND periodo_fim <= ? AND (? IS NULL OR periodo_fim > ? OR indicador_id > ?)
		  ORDER BY periodo_fim, indicador_id
		  LIMIT ?`, args,
		func(r *sql.Rows) (acessobd.LinhaIndicador, acessobd.Cursor, error) {
			var l acessobd.LinhaIndicador
			var id int64
			err := r.Scan(&id, &l.Nome, &l.Ambito, &l.Valor, &l.Unidade, &l.PeriodoInicio, &l.PeriodoFim)
			return l, acessobd.Cursor{Em: l.PeriodoFim, ID: strconv.FormatInt(id, 10)}, err
		})
}

// consultarAnomalias não devolve o payload_original: pode ter qualquer coisa que uma fonte tenha enviado.
func consultarAnomalias(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	p, args, err := lerPagina(params, true)
	if err != nil {
		return nil, err
	}
	return pagina(ctx, tx, p.Limite,
		`SELECT anomalia_id, evento_id, fonte_id, espaco_id, origem, motivo, detetado_em
		   FROM indicadores.anomalia_evento
		  WHERE detetado_em >= ? AND detetado_em <= ? AND (? IS NULL OR detetado_em > ? OR anomalia_id > ?)
		  ORDER BY detetado_em, anomalia_id
		  LIMIT ?`, args,
		func(r *sql.Rows) (acessobd.LinhaAnomalia, acessobd.Cursor, error) {
			var l acessobd.LinhaAnomalia
			var id int64
			var evento, fonte, espaco, origem sql.NullString
			err := r.Scan(&id, &evento, &fonte, &espaco, &origem, &l.Motivo, &l.DetetadoEm)
			l.EventoID, l.FonteID, l.EspacoID, l.Origem = textoNulo(evento), textoNulo(fonte), textoNulo(espaco), textoNulo(origem)
			return l, acessobd.Cursor{Em: l.DetetadoEm, ID: strconv.FormatInt(id, 10)}, err
		})
}

// registarExportacao grava a exportação e a auditoria CRIADA na mesma transação: não há exportação sem auditoria.
func registarExportacao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.RegistarExportacaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !mensagens.IDValido(p.ExportacaoID) || p.Ficheiro == "" || len(p.Ficheiro) > 255 || p.Linhas < 0 ||
		p.Utilizador == "" || len(p.Utilizador) > 64 || p.Em.IsZero() || p.Desde.IsZero() || p.Ate.Before(p.Desde) {
		return nil, ErrValidacao
	}
	switch p.Tipo {
	case acessobd.ExportacaoMovimentos, acessobd.ExportacaoIndicadores, acessobd.ExportacaoAnomalias:
	default:
		return nil, ErrValidacao
	}
	if p.Formato != acessobd.FormatoCSV && p.Formato != acessobd.FormatoJSON {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO indicadores.exportacao (exportacao_id, tipo, formato, desde, ate, ficheiro, linhas, pedida_por, criada_em)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ExportacaoID, p.Tipo, p.Formato, p.Desde.UTC(), p.Ate.UTC(), p.Ficheiro, p.Linhas, p.Utilizador, p.Em.UTC()); err != nil {
		return nil, err
	}
	return map[string]any{}, auditarExportacao(ctx, tx, p.ExportacaoID, "CRIADA", p.Utilizador, p.Em)
}

func auditarExportacao(ctx context.Context, tx *sql.Tx, id, acao, utilizador string, em time.Time) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO indicadores.auditoria_exportacao (exportacao_id, acao, utilizador, em) VALUES (?, ?, ?, ?)`,
		id, acao, utilizador, em.UTC())
	return err
}

func registarDescarga(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.RegistarDescargaParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !mensagens.IDValido(p.ExportacaoID) || p.Utilizador == "" || len(p.Utilizador) > 64 || p.Em.IsZero() {
		return nil, ErrValidacao
	}
	r := acessobd.ExportacaoRegistada{ExportacaoID: p.ExportacaoID}
	if err := tx.QueryRowContext(ctx, `SELECT tipo, formato FROM indicadores.exportacao WHERE exportacao_id = ?`,
		p.ExportacaoID).Scan(&r.Tipo, &r.Formato); err != nil {
		return nil, semLinhas(err)
	}
	return r, auditarExportacao(ctx, tx, p.ExportacaoID, "DESCARREGADA", p.Utilizador, p.Em)
}

// anonimizarAntigos apaga (NULL) o viatura_id dos eventos e das escalas anteriores ao corte. O resto da linha fica:
// os contadores e a reconstrução do estado não dependem da viatura.
func anonimizarAntigos(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.AnonimizarAntigosParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.AntesDe.IsZero() || p.Limite < 1 || p.Limite > 10000 {
		return nil, ErrValidacao
	}
	var out acessobd.AnonimizarAntigosResultado
	for _, t := range []struct {
		consulta string
		n        *int64
	}{
		{`UPDATE estado_virtual.evento_processado SET viatura_id = NULL WHERE viatura_id IS NOT NULL AND ts_evento < ? LIMIT ?`, &out.Eventos},
		{`UPDATE alocacao.escala SET viatura_id = NULL WHERE viatura_id IS NOT NULL AND partida_prevista < ? LIMIT ?`, &out.Escalas},
	} {
		r, err := tx.ExecContext(ctx, t.consulta, p.AntesDe.UTC(), p.Limite)
		if err != nil {
			return nil, err
		}
		if *t.n, err = r.RowsAffected(); err != nil {
			return nil, err
		}
		out.Restam = out.Restam || *t.n == int64(p.Limite)
	}
	return out, nil
}
