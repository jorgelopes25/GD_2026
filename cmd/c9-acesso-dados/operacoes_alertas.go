package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C6 sobre as regras de alerta e os alertas emitidos (T32).
func init() {
	registar(Operacao{Nome: "indicadores.listar_regras", Esquemas: []string{"indicadores"}, SoLeitura: true, Executar: listarRegras})
	registar(Operacao{Nome: "indicadores.gravar_regra", Esquemas: []string{"indicadores"}, Executar: gravarRegra})
	registar(Operacao{Nome: "indicadores.gravar_alerta", Esquemas: []string{"indicadores"}, Executar: gravarAlerta})
	registar(Operacao{Nome: "indicadores.atualizar_alerta", Esquemas: []string{"indicadores"}, Executar: atualizarAlerta})
	registar(Operacao{Nome: "indicadores.listar_alertas_abertos", Esquemas: []string{"indicadores"}, SoLeitura: true, Executar: listarAlertasAbertos})
}

const colunasRegra = `r.regra_id, r.versao, r.nome, r.tipo, r.metrica, r.ambito, r.operador, r.limiar, r.duracao_s,
	r.severidade, r.ativa, r.criada_por, r.criada_em`

// listarRegras devolve cada regra na sua última versão, pela ordem do identificador.
func listarRegras(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	linhas, err := tx.QueryContext(ctx, `SELECT `+colunasRegra+`
		   FROM indicadores.regra_alerta r
		   JOIN (SELECT regra_id, MAX(versao) AS versao FROM indicadores.regra_alerta GROUP BY regra_id) u
		     ON u.regra_id = r.regra_id AND u.versao = r.versao
		  ORDER BY r.regra_id`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []acessobd.RegraAlerta{}
	for linhas.Next() {
		r, err := lerRegra(linhas)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, linhas.Err()
}

func lerRegra(l interface{ Scan(...any) error }) (acessobd.RegraAlerta, error) {
	var r acessobd.RegraAlerta
	var ambito, operador sql.NullString
	var limiar sql.NullFloat64
	if err := l.Scan(&r.RegraID, &r.Versao, &r.Nome, &r.Tipo, &r.Metrica, &ambito, &operador, &limiar, &r.DuracaoS,
		&r.Severidade, &r.Ativa, &r.CriadaPor, &r.CriadaEm); err != nil {
		return r, err
	}
	r.Ambito, r.Operador = textoNulo(ambito), textoNulo(operador)
	if limiar.Valid {
		r.Limiar = &limiar.Float64
	}
	return r, nil
}

// regraValida aplica as regras da tabela: LIMIAR com operador e limiar, EVENTO sem eles.
func regraValida(r acessobd.RegraAlerta) bool {
	if r.RegraID == "" || len(r.RegraID) > 64 || r.Nome == "" || utf8.RuneCountInString(r.Nome) > 100 ||
		r.Metrica == "" || len(r.Metrica) > 100 || !textoOpcionalAte(r.Ambito, 80) ||
		r.DuracaoS < 0 || r.DuracaoS > 86400 || !r.Severidade.Valido() {
		return false
	}
	switch r.Tipo {
	case acessobd.RegraLimiar:
		if r.Operador == nil || r.Limiar == nil || math.IsNaN(*r.Limiar) || math.IsInf(*r.Limiar, 0) || math.Abs(*r.Limiar) >= 1e10 {
			return false
		}
		switch *r.Operador {
		case ">", ">=", "<", "<=", "=":
			return true
		}
		return false
	case acessobd.RegraEvento:
		return r.Operador == nil && r.Limiar == nil
	}
	return false
}

// gravarRegra acrescenta a versão seguinte de uma regra. O FOR UPDATE serializa duas gravações da mesma regra:
// a segunda vê a versão da primeira e responde CONFLITO se tinha visto outra.
func gravarRegra(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.GravarRegraParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !regraValida(p.Regra) || p.VersaoEsperada < 0 || p.Utilizador == "" || len(p.Utilizador) > 64 || p.Agora.IsZero() {
		return nil, ErrValidacao
	}
	var atual sql.NullInt64
	if err := tx.QueryRowContext(ctx,
		`SELECT MAX(versao) FROM indicadores.regra_alerta WHERE regra_id = ? FOR UPDATE`, p.Regra.RegraID).Scan(&atual); err != nil {
		return nil, err
	}
	if int(atual.Int64) != p.VersaoEsperada {
		return nil, ErrConflito
	}
	r := p.Regra
	r.Versao, r.CriadaPor, r.CriadaEm = p.VersaoEsperada+1, p.Utilizador, p.Agora.UTC().Truncate(time.Millisecond)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO indicadores.regra_alerta
		   (regra_id, versao, nome, tipo, metrica, ambito, operador, limiar, duracao_s, severidade, ativa, criada_por, criada_em)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.RegraID, r.Versao, r.Nome, r.Tipo, r.Metrica, r.Ambito, r.Operador, r.Limiar, r.DuracaoS, string(r.Severidade),
		r.Ativa, r.CriadaPor, r.CriadaEm); err != nil {
		return nil, err
	}
	return r, nil
}

// gravarAlerta guarda um alerta novo (ATIVO). alerta_id é a chave: uma repetição responde DUPLICADO.
func gravarAlerta(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var a mensagens.Alerta
	if err := lerParams(params, &a); err != nil {
		return nil, err
	}
	if a.Validar() != nil || a.Estado != mensagens.AlertaAtivo || len(a.AlertaID) > 64 || len(a.RegraID) > 64 ||
		a.Referencia == "" || utf8.RuneCountInString(a.Referencia) > 100 || utf8.RuneCountInString(a.Titulo) > 150 ||
		utf8.RuneCountInString(a.Descricao) > 500 {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO indicadores.alerta_emitido
		   (alerta_id, regra_id, regra_versao, severidade, referencia, titulo, descricao, estado, emitido_em)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.AlertaID, a.RegraID, a.RegraVersao, string(a.Severidade), a.Referencia, a.Titulo, a.Descricao, string(a.Estado),
		a.EmitidoEm.UTC()); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

const colunasAlerta = `alerta_id, regra_id, regra_versao, severidade, referencia, titulo, descricao, estado, emitido_em,
	reconhecido_em, resolvido_em`

func lerAlerta(l interface{ Scan(...any) error }) (mensagens.Alerta, error) {
	var a mensagens.Alerta
	var reconhecido, resolvido sql.NullTime
	if err := l.Scan(&a.AlertaID, &a.RegraID, &a.RegraVersao, &a.Severidade, &a.Referencia, &a.Titulo, &a.Descricao,
		&a.Estado, &a.EmitidoEm, &reconhecido, &resolvido); err != nil {
		return a, err
	}
	a.AlteradoEm = a.EmitidoEm
	for _, t := range []sql.NullTime{reconhecido, resolvido} {
		if t.Valid && t.Time.After(a.AlteradoEm) {
			a.AlteradoEm = t.Time
		}
	}
	return a, nil
}

// atualizarAlerta muda o estado de um alerta, só a partir do estado esperado. Transições: ATIVO → RECONHECIDO,
// ATIVO → RESOLVIDO e RECONHECIDO → RESOLVIDO. Devolve o alerta como ficou.
func atualizarAlerta(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.AtualizarAlertaParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	valida := (p.DeEstado == mensagens.AlertaAtivo && p.Estado == mensagens.AlertaReconhecido && p.ReconhecidoPor != nil &&
		*p.ReconhecidoPor != "" && len(*p.ReconhecidoPor) <= 64) ||
		((p.DeEstado == mensagens.AlertaAtivo || p.DeEstado == mensagens.AlertaReconhecido) && p.Estado == mensagens.AlertaResolvido)
	if !valida || p.AlertaID == "" || p.Em.IsZero() {
		return nil, ErrValidacao
	}
	em := p.Em.UTC()
	var res sql.Result
	var err error
	if p.Estado == mensagens.AlertaReconhecido {
		res, err = tx.ExecContext(ctx, `UPDATE indicadores.alerta_emitido SET estado = ?, reconhecido_por = ?, reconhecido_em = ?
			 WHERE alerta_id = ? AND estado = ?`, string(p.Estado), *p.ReconhecidoPor, em, p.AlertaID, string(p.DeEstado))
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE indicadores.alerta_emitido SET estado = ?, resolvido_em = ?
			 WHERE alerta_id = ? AND estado = ?`, string(p.Estado), em, p.AlertaID, string(p.DeEstado))
	}
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	a, err := lerAlerta(tx.QueryRowContext(ctx, `SELECT `+colunasAlerta+` FROM indicadores.alerta_emitido WHERE alerta_id = ?`, p.AlertaID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNaoEncontrado
	}
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrConflito // existe, mas já não estava no estado esperado
	}
	return a, nil
}

// listarAlertasAbertos devolve os alertas ATIVO e RECONHECIDO, os mais antigos primeiro.
func listarAlertasAbertos(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	linhas, err := tx.QueryContext(ctx, `SELECT `+colunasAlerta+` FROM indicadores.alerta_emitido
		  WHERE estado IN ('ATIVO', 'RECONHECIDO') ORDER BY emitido_em, alerta_id`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []mensagens.Alerta{}
	for linhas.Next() {
		a, err := lerAlerta(linhas)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, linhas.Err()
}
