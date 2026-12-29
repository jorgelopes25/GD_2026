package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C4 sobre o esquema alocacao (escalas e atribuições).
func init() {
	registar(Operacao{Nome: "alocacao.gravar_escala", Esquemas: []string{"alocacao"}, Executar: gravarEscala})
	registar(Operacao{Nome: "alocacao.listar_escalas", Esquemas: []string{"alocacao"}, SoLeitura: true, Executar: listarEscalas})
	registar(Operacao{Nome: "alocacao.gravar_atribuicao", Esquemas: []string{"alocacao"}, Executar: gravarAtribuicao})
	registar(Operacao{Nome: "alocacao.atualizar_atribuicao", Esquemas: []string{"alocacao"}, Executar: atualizarAtribuicao})
	registar(Operacao{Nome: "alocacao.confirmar_realocacao", Esquemas: []string{"alocacao"}, Executar: confirmarRealocacao})
	registar(Operacao{Nome: "alocacao.listar_atribuicoes", Esquemas: []string{"alocacao"}, SoLeitura: true, Executar: listarAtribuicoes})
}

// Limites das colunas (VARCHAR(64) e VARCHAR(255)).
const (
	maxIdAlocacao   = 64
	maxMotivoAtrib  = 255
	maxComprimentoM = 999.99 // DECIMAL(5,2)
)

func idValido(s string) bool { return s != "" && len(s) <= maxIdAlocacao }

func idOpcionalValido(s *string) bool { return s == nil || idValido(*s) }

// gravarEscala insere ou substitui a escala de um serviço (a última versão vinda do tópico escalas ganha).
func gravarEscala(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var e mensagens.Escala
	if err := lerParams(params, &e); err != nil {
		return nil, err
	}
	if e.Validar() != nil || len(e.ServicoID) > maxIdAlocacao || !idOpcionalValido(e.ViaturaID) || !idOpcionalValido(e.EspacoPreferido) ||
		e.ComprimentoM > maxComprimentoM || !e.PartidaPrevista.After(e.ChegadaPrevista) {
		return nil, ErrValidacao
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO alocacao.escala
		   (servico_id, viatura_id, tipo_viatura, comprimento_m, espaco_preferido, chegada_prevista, partida_prevista, recebida_em)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE
		   viatura_id = VALUES(viatura_id), tipo_viatura = VALUES(tipo_viatura), comprimento_m = VALUES(comprimento_m),
		   espaco_preferido = VALUES(espaco_preferido), chegada_prevista = VALUES(chegada_prevista),
		   partida_prevista = VALUES(partida_prevista), recebida_em = VALUES(recebida_em)`,
		e.ServicoID, e.ViaturaID, string(e.TipoViatura), e.ComprimentoM, e.EspacoPreferido,
		e.ChegadaPrevista.UTC(), e.PartidaPrevista.UTC(), e.RecebidaEm.UTC())
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// listarEscalas devolve as escalas com chegada prevista em [desde, ate] (ate opcional).
func listarEscalas(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ListarEscalasParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.Desde.IsZero() || (p.Ate != nil && p.Ate.Before(p.Desde)) {
		return nil, ErrValidacao
	}
	var ate any
	if p.Ate != nil {
		ate = p.Ate.UTC()
	}
	linhas, err := tx.QueryContext(ctx,
		`SELECT servico_id, viatura_id, tipo_viatura, comprimento_m, espaco_preferido, chegada_prevista, partida_prevista, recebida_em
		   FROM alocacao.escala
		  WHERE chegada_prevista >= ? AND (? IS NULL OR chegada_prevista <= ?)
		  ORDER BY chegada_prevista, servico_id`,
		p.Desde.UTC(), ate, ate)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []mensagens.Escala{}
	for linhas.Next() {
		var e mensagens.Escala
		var viatura, preferido sql.NullString
		if err := linhas.Scan(&e.ServicoID, &viatura, &e.TipoViatura, &e.ComprimentoM, &preferido,
			&e.ChegadaPrevista, &e.PartidaPrevista, &e.RecebidaEm); err != nil {
			return nil, err
		}
		e.ViaturaID, e.EspacoPreferido = textoNulo(viatura), textoNulo(preferido)
		out = append(out, e)
	}
	return out, linhas.Err()
}

// validarAtribuicao verifica uma atribuição completa antes de a gravar.
func validarAtribuicao(a mensagens.Atribuicao) bool {
	return a.Validar() == nil && idValido(a.AtribuicaoID) && idValido(a.ServicoID) && idValido(a.EspacoID) &&
		idValido(a.DecididoPor) && !a.DecididoEm.IsZero() && a.FimPrevisto.After(a.InicioPrevisto) &&
		utf8.RuneCountInString(a.Motivo) <= maxMotivoAtrib && idOpcionalValido(a.SubstituiID)
}

// gravarAtribuicao insere uma atribuição nova. Uma atribuição com o mesmo id bate na chave primária e o executor
// responde DUPLICADO. criada_em e atualizada_em são o decidido_em (o instante vem de quem decide, não da BD).
func gravarAtribuicao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var a mensagens.Atribuicao
	if err := lerParams(params, &a); err != nil {
		return nil, err
	}
	if !validarAtribuicao(a) {
		return nil, ErrValidacao
	}
	var ocupado any
	if a.OcupadoDesde != nil {
		ocupado = a.OcupadoDesde.UTC()
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO alocacao.atribuicao
		   (atribuicao_id, servico_id, espaco_id, inicio_previsto, fim_previsto, estado, motivo, substitui_id,
		    ocupado_desde, decidido_por, decidido_em, criada_em, atualizada_em)
		 VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?)`,
		a.AtribuicaoID, a.ServicoID, a.EspacoID, a.InicioPrevisto.UTC(), a.FimPrevisto.UTC(), string(a.Estado), a.Motivo,
		a.SubstituiID, ocupado, a.DecididoPor, a.DecididoEm.UTC(), a.DecididoEm.UTC(), a.DecididoEm.UTC())
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// atualizarAtribuicao muda o estado com verificação do estado atual (RNF06: duas decisões em simultâneo não
// passam as duas). Devolve a atribuição como ficou.
func atualizarAtribuicao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.AtualizarAtribuicaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !idValido(p.AtribuicaoID) || !p.Estado.Valido() || !p.EstadoEsperado.Valido() || p.Agora.IsZero() ||
		(p.Motivo != nil && utf8.RuneCountInString(*p.Motivo) > maxMotivoAtrib) || !idOpcionalValido(p.DecididoPor) {
		return nil, ErrValidacao
	}
	var ocupado, decididoEm any
	if p.OcupadoDesde != nil {
		ocupado = p.OcupadoDesde.UTC()
	}
	if p.DecididoEm != nil {
		decididoEm = p.DecididoEm.UTC()
	}
	r, err := tx.ExecContext(ctx,
		`UPDATE alocacao.atribuicao
		    SET estado = ?, ocupado_desde = COALESCE(?, ocupado_desde), motivo = COALESCE(?, motivo),
		        decidido_por = COALESCE(?, decidido_por), decidido_em = COALESCE(?, decidido_em), atualizada_em = ?
		  WHERE atribuicao_id = ? AND estado = ?`,
		string(p.Estado), ocupado, p.Motivo, p.DecididoPor, decididoEm, p.Agora.UTC(), p.AtribuicaoID, string(p.EstadoEsperado))
	if err != nil {
		return nil, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return nil, err
	}
	a, err := obterAtribuicao(ctx, tx, p.AtribuicaoID)
	if err != nil {
		return nil, err // ErrNaoEncontrado se não existe
	}
	if n == 0 {
		return nil, ErrConflito
	}
	return a, nil
}

// confirmarRealocacao faz as duas mudanças da confirmação na mesma transação, com verificação de estado (RNF06):
// a proposta PROPOSTA → ATIVA e a original ATIVA → REALOCADA. Se uma delas já não estiver no estado esperado,
// devolve ErrConflito e o executor desfaz a transação (nenhuma das duas muda).
func confirmarRealocacao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ConfirmarRealocacaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !idValido(p.PropostaID) || !idValido(p.OriginalID) || p.PropostaID == p.OriginalID || !idValido(p.Utilizador) || p.Agora.IsZero() {
		return nil, ErrValidacao
	}
	proposta, err := obterAtribuicao(ctx, tx, p.PropostaID)
	if err != nil {
		return nil, err
	}
	if proposta.SubstituiID == nil || *proposta.SubstituiID != p.OriginalID {
		return nil, ErrValidacao // a proposta não substitui esta original
	}
	agora := p.Agora.UTC()
	r, err := tx.ExecContext(ctx,
		`UPDATE alocacao.atribuicao SET estado = 'ATIVA', decidido_por = ?, decidido_em = ?, atualizada_em = ?
		  WHERE atribuicao_id = ? AND estado = 'PROPOSTA'`,
		p.Utilizador, agora, agora, p.PropostaID)
	if err != nil {
		return nil, err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return nil, err
		}
		return nil, ErrConflito
	}
	r, err = tx.ExecContext(ctx,
		`UPDATE alocacao.atribuicao SET estado = 'REALOCADA', atualizada_em = ?
		  WHERE atribuicao_id = ? AND estado = 'ATIVA'`,
		agora, p.OriginalID)
	if err != nil {
		return nil, err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return nil, err
		}
		return nil, ErrConflito
	}
	var out acessobd.RealocacaoConfirmada
	if out.Proposta, err = obterAtribuicao(ctx, tx, p.PropostaID); err != nil {
		return nil, err
	}
	if out.Original, err = obterAtribuicao(ctx, tx, p.OriginalID); err != nil {
		return nil, err
	}
	return out, nil
}

const colunasAtribuicao = `atribuicao_id, servico_id, espaco_id, inicio_previsto, fim_previsto, estado, motivo, substitui_id,
		ocupado_desde, decidido_por, decidido_em`

func lerAtribuicao(s interface{ Scan(...any) error }) (mensagens.Atribuicao, error) {
	var a mensagens.Atribuicao
	var motivo, substitui sql.NullString
	var ocupado sql.NullTime
	if err := s.Scan(&a.AtribuicaoID, &a.ServicoID, &a.EspacoID, &a.InicioPrevisto, &a.FimPrevisto, &a.Estado, &motivo,
		&substitui, &ocupado, &a.DecididoPor, &a.DecididoEm); err != nil {
		return a, err
	}
	a.Motivo = motivo.String
	a.SubstituiID = textoNulo(substitui)
	if ocupado.Valid {
		t := ocupado.Time
		a.OcupadoDesde = &t
	}
	return a, nil
}

func obterAtribuicao(ctx context.Context, tx *sql.Tx, id string) (mensagens.Atribuicao, error) {
	a, err := lerAtribuicao(tx.QueryRowContext(ctx,
		`SELECT `+colunasAtribuicao+` FROM alocacao.atribuicao WHERE atribuicao_id = ?`, id))
	if err == sql.ErrNoRows {
		return a, ErrNaoEncontrado
	}
	return a, err
}

// listarAtribuicoes devolve as atribuições nos estados pedidos. Os estados são validados contra o enum e vão num
// único parâmetro para FIND_IN_SET: a consulta é fixa, seja qual for o número de estados.
func listarAtribuicoes(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ListarAtribuicoesParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if len(p.Estados) == 0 {
		return nil, ErrValidacao
	}
	nomes := make([]string, 0, len(p.Estados))
	for _, e := range p.Estados {
		if !e.Valido() {
			return nil, ErrValidacao
		}
		nomes = append(nomes, string(e))
	}
	var desde any
	if p.Desde != nil {
		desde = p.Desde.UTC()
	}
	linhas, err := tx.QueryContext(ctx,
		`SELECT `+colunasAtribuicao+` FROM alocacao.atribuicao
		  WHERE FIND_IN_SET(estado, ?) > 0 AND (? IS NULL OR fim_previsto >= ?)
		  ORDER BY inicio_previsto, atribuicao_id`,
		strings.Join(nomes, ","), desde, desde)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []mensagens.Atribuicao{}
	for linhas.Next() {
		a, err := lerAtribuicao(linhas)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, linhas.Err()
}
