package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C4 sobre alocacao.comando_sinalizacao (outbox dos comandos aos painéis, T28).
func init() {
	esq := []string{"alocacao", "topologia"}
	registar(Operacao{Nome: "alocacao.gravar_comando_sinalizacao", Esquemas: esq, Executar: gravarComandoSinalizacao})
	registar(Operacao{Nome: "alocacao.marcar_comando_publicado", Esquemas: esq[:1], Executar: marcarComandoPublicado})
	registar(Operacao{Nome: "alocacao.marcar_comando_expirado", Esquemas: esq[:1], Executar: marcarComandoExpirado})
	registar(Operacao{Nome: "alocacao.listar_comandos_pendentes", Esquemas: esq[:1], SoLeitura: true, Executar: listarComandosPendentes})
	registar(Operacao{Nome: "alocacao.listar_ultimos_comandos", Esquemas: esq[:1], SoLeitura: true, Executar: listarUltimosComandos})
	registar(Operacao{Nome: "alocacao.atualizar_comando", Esquemas: esq[:1], Executar: atualizarComando})
}

// Limites das colunas.
const (
	maxCausaRef  = 100
	maxValidadeS = 24 * 3600
	maxLatencia  = 1 << 30
)

// selectComando lê o comando com o texto (servico_id da atribuição em causa_ref, para ATRIBUIDO e ALERTA) e se é
// a última versão do atuador.
const selectComando = `SELECT c.comando_id, c.atuador_id, c.estado_desejado, c.versao, COALESCE(a.servico_id, ''), c.causa_tipo,
		c.causa_ref, c.emitido_em, c.validade_s, c.estado, c.tentativas, c.publicado_em,
		c.versao = (SELECT MAX(m.versao) FROM alocacao.comando_sinalizacao m WHERE m.atuador_id = c.atuador_id)
	  FROM alocacao.comando_sinalizacao c
	  LEFT JOIN alocacao.atribuicao a ON a.atribuicao_id = c.causa_ref AND c.estado_desejado IN ('ATRIBUIDO', 'ALERTA')`

func lerComando(s interface{ Scan(...any) error }) (acessobd.ComandoSinalizacao, error) {
	var c acessobd.ComandoSinalizacao
	var causa sql.NullString
	var publicado sql.NullTime
	if err := s.Scan(&c.ComandoID, &c.AtuadorID, &c.EstadoDesejado, &c.Versao, &c.Texto, &c.CausaTipo, &causa, &c.EmitidoEm,
		&c.ValidadeS, &c.Estado, &c.Tentativas, &publicado, &c.MaisRecente); err != nil {
		return c, err
	}
	c.CausaRef = textoNulo(causa)
	if publicado.Valid {
		t := publicado.Time
		c.PublicadoEm = &t
	}
	return c, nil
}

func obterComando(ctx context.Context, tx *sql.Tx, id string) (acessobd.ComandoSinalizacao, error) {
	c, err := lerComando(tx.QueryRowContext(ctx, selectComando+` WHERE c.comando_id = ?`, id))
	return c, semLinhas(err)
}

func listarComandos(ctx context.Context, tx *sql.Tx, onde string, args ...any) ([]acessobd.ComandoSinalizacao, error) {
	linhas, err := tx.QueryContext(ctx, selectComando+` WHERE `+onde+` ORDER BY c.atuador_id, c.versao`, args...)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	lista := []acessobd.ComandoSinalizacao{}
	for linhas.Next() {
		c, err := lerComando(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, c)
	}
	return lista, linhas.Err()
}

// gravarComandoSinalizacao insere um comando PENDENTE com a versão seguinte do atuador. Recusa atuadores que não
// existem, que não são SINALIZACAO ou que estão inativos (RNF12: a guarda do C8 repete esta verificação).
func gravarComandoSinalizacao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.GravarComandoSinalizacaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if !idValido(p.AtuadorID) || !p.EstadoDesejado.Valido() || (p.CausaTipo != acessobd.CausaAtribuicao && p.CausaTipo != acessobd.CausaAlerta) ||
		(p.CausaRef != nil && (*p.CausaRef == "" || len(*p.CausaRef) > maxCausaRef)) || p.ValidadeS < 1 || p.ValidadeS > maxValidadeS ||
		p.EmitidoEm.IsZero() {
		return nil, ErrValidacao
	}
	var tipo string
	var ativo bool
	err := tx.QueryRowContext(ctx, `SELECT tipo, ativo FROM topologia.atuador WHERE atuador_id = ?`, p.AtuadorID).Scan(&tipo, &ativo)
	if err != nil {
		return nil, semLinhas(err)
	}
	if tipo != string(mensagens.AtuadorSinalizacao) || !ativo {
		return nil, fmt.Errorf("%w: atuador %s não é SINALIZACAO ativo", ErrValidacao, p.AtuadorID)
	}
	var versao int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(versao), 0) FROM alocacao.comando_sinalizacao WHERE atuador_id = ? FOR UPDATE`, p.AtuadorID).Scan(&versao); err != nil {
		return nil, err
	}
	versao++
	id := fmt.Sprintf("%s-%d", p.AtuadorID, versao)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO alocacao.comando_sinalizacao
		   (comando_id, atuador_id, estado_desejado, versao, causa_tipo, causa_ref, emitido_em, validade_s, estado)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'PENDENTE')`,
		id, p.AtuadorID, string(p.EstadoDesejado), versao, p.CausaTipo, p.CausaRef, p.EmitidoEm.UTC(), p.ValidadeS); err != nil {
		return nil, err
	}
	return obterComando(ctx, tx, id)
}

// marcarComandoPublicado regista o instante da publicação em comandos-atuacao.
func marcarComandoPublicado(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.MarcarComandoPublicadoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.ComandoID == "" || len(p.ComandoID) > maxCausaRef || p.Agora.IsZero() {
		return nil, ErrValidacao
	}
	r, err := tx.ExecContext(ctx, `UPDATE alocacao.comando_sinalizacao SET publicado_em = ? WHERE comando_id = ?`, p.Agora.UTC(), p.ComandoID)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if _, err := obterComando(ctx, tx, p.ComandoID); err != nil {
			return nil, err
		}
	}
	return map[string]any{}, nil
}

// marcarComandoExpirado passa um comando PENDENTE a EXPIRADO; noutro estado é CONFLITO.
func marcarComandoExpirado(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.MarcarComandoExpiradoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.ComandoID == "" || len(p.ComandoID) > maxCausaRef {
		return nil, ErrValidacao
	}
	r, err := tx.ExecContext(ctx, `UPDATE alocacao.comando_sinalizacao SET estado = 'EXPIRADO' WHERE comando_id = ? AND estado = 'PENDENTE'`, p.ComandoID)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if _, err := obterComando(ctx, tx, p.ComandoID); err != nil {
			return nil, err
		}
		return nil, ErrConflito
	}
	return map[string]any{}, nil
}

// listarComandosPendentes: PENDENTE por publicar, ou publicados há mais do que a validade sem confirmação.
func listarComandosPendentes(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ListarComandosPendentesParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.Agora.IsZero() {
		return nil, ErrValidacao
	}
	return listarComandos(ctx, tx, `c.estado = 'PENDENTE' AND (c.publicado_em IS NULL OR TIMESTAMPADD(SECOND, c.validade_s, c.publicado_em) < ?)`,
		p.Agora.UTC())
}

// listarUltimosComandos devolve a última versão de cada atuador (o C4 lê-a no arranque para não reemitir o que já
// está pedido).
func listarUltimosComandos(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p struct{}
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	return listarComandos(ctx, tx, `c.versao = (SELECT MAX(u.versao) FROM alocacao.comando_sinalizacao u WHERE u.atuador_id = c.atuador_id)`)
}

// atualizarComando aplica a confirmação do C8. Ignora (aplicada falso) as confirmações de comandos desconhecidos,
// já decididos ou de versões antigas do atuador. Um FALHADO com validade por expirar e menos de max_tentativas
// fica PENDENTE com tentativas+1 e publicado_em a NULL, e pede reenvio.
func atualizarComando(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.AtualizarComandoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.ComandoID == "" || len(p.ComandoID) > maxCausaRef || p.Versao < 1 || !p.Resultado.Valido() || p.Resultado == mensagens.ComandoPendente ||
		(p.EstadoLido != nil && !p.EstadoLido.Valido()) || p.LatenciaMs < 0 || p.LatenciaMs > maxLatencia || p.ConfirmadoEm.IsZero() ||
		p.MaxTentativas < 1 {
		return nil, ErrValidacao
	}
	atual, err := lerComando(tx.QueryRowContext(ctx, selectComando+` WHERE c.comando_id = ? FOR UPDATE`, p.ComandoID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return acessobd.ComandoAtualizado{}, nil
		}
		return nil, err
	}
	if atual.Versao != p.Versao || !atual.MaisRecente || atual.Estado != mensagens.ComandoPendente {
		return acessobd.ComandoAtualizado{Comando: &atual}, nil
	}
	var lido any
	if p.EstadoLido != nil {
		lido = string(*p.EstadoLido)
	}
	expira := atual.EmitidoEm.Add(segundos(atual.ValidadeS))
	if p.Resultado == mensagens.ComandoFalhado && p.ConfirmadoEm.Before(expira) && atual.Tentativas+1 < p.MaxTentativas {
		if _, err := tx.ExecContext(ctx,
			`UPDATE alocacao.comando_sinalizacao SET tentativas = tentativas + 1, publicado_em = NULL WHERE comando_id = ?`, p.ComandoID); err != nil {
			return nil, err
		}
		depois, err := obterComando(ctx, tx, p.ComandoID)
		if err != nil {
			return nil, err
		}
		return acessobd.ComandoAtualizado{Aplicada: true, Reenviar: true, Comando: &depois}, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE alocacao.comando_sinalizacao SET estado = ?, estado_lido = ?, latencia_ms = ?, confirmado_em = ? WHERE comando_id = ?`,
		string(p.Resultado), lido, p.LatenciaMs, p.ConfirmadoEm.UTC(), p.ComandoID); err != nil {
		return nil, err
	}
	depois, err := obterComando(ctx, tx, p.ComandoID)
	if err != nil {
		return nil, err
	}
	return acessobd.ComandoAtualizado{Aplicada: true, Comando: &depois}, nil
}

func segundos(n int) time.Duration { return time.Duration(n) * time.Second }
