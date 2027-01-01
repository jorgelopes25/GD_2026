package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
)

// tiposProjecao são os tipos de projeção que o C0 guarda. Qualquer outro é ErrValidacao.
// São os da T24 e do comentário de leitura.projecao (14_leitura_extra.sql).
var tiposProjecao = map[string]bool{
	"ESPACO": true, "PARQUE": true, "CONFIGURACAO": true, "ATRIBUICAO": true,
	"ALERTA": true, "PREVISAO": true, "INDICADOR": true, "SIMULACAO": true,
}

// Operações do C0 sobre o esquema leitura: projeções, posições, utilizadores, sessões e auditoria.
func init() {
	registar(Operacao{Nome: "leitura.aplicar_projecoes", Esquemas: []string{"leitura"}, Executar: aplicarProjecoes})
	registar(Operacao{Nome: "leitura.carregar", Esquemas: []string{"leitura"}, SoLeitura: true, Executar: carregarLeitura})
	registar(Operacao{Nome: "leitura.obter_utilizador", Esquemas: []string{"leitura"}, SoLeitura: true, Executar: obterUtilizador})
	registar(Operacao{Nome: "leitura.criar_utilizador", Esquemas: []string{"leitura"}, Executar: criarUtilizador})
	registar(Operacao{Nome: "leitura.contar_utilizadores", Esquemas: []string{"leitura"}, SoLeitura: true, Executar: contarUtilizadores})
	registar(Operacao{Nome: "leitura.criar_sessao", Esquemas: []string{"leitura"}, Executar: criarSessao})
	registar(Operacao{Nome: "leitura.tocar_sessao", Esquemas: []string{"leitura"}, Executar: tocarSessao})
	registar(Operacao{Nome: "leitura.terminar_sessao", Esquemas: []string{"leitura"}, Executar: terminarSessao})
	registar(Operacao{Nome: "leitura.registar_auditoria", Esquemas: []string{"leitura"}, Executar: registarAuditoria})
	registar(Operacao{Nome: "leitura.concluir_auditoria", Esquemas: []string{"leitura"}, Executar: concluirAuditoria})
}

// aplicarProjecoes aplica um lote de projeções e avança as posições. Tudo numa transação: ou o lote inteiro
// fica, ou nada, e as posições nunca avançam sem a projeção correspondente.
func aplicarProjecoes(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.AplicarProjecoesParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	for _, pr := range p.Projecoes {
		if !tiposProjecao[pr.Tipo] || pr.Chave == "" {
			return nil, ErrValidacao
		}
		if pr.Remover {
			if _, err := tx.ExecContext(ctx, `DELETE FROM leitura.projecao WHERE tipo = ? AND chave = ?`, pr.Tipo, pr.Chave); err != nil {
				return nil, err
			}
			continue
		}
		if !json.Valid(pr.Dados) {
			return nil, ErrValidacao
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO leitura.projecao (tipo, chave, dados, atualizado_em) VALUES (?, ?, ?, ?) AS nova
			 ON DUPLICATE KEY UPDATE dados = nova.dados, atualizado_em = nova.atualizado_em`,
			pr.Tipo, pr.Chave, string(pr.Dados), pr.AtualizadoEm.UTC()); err != nil {
			return nil, err
		}
	}
	for _, pos := range p.Posicoes {
		if pos.Topico == "" {
			return nil, ErrValidacao
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO leitura.posicao_topico (topico, particao, posicao) VALUES (?, ?, ?) AS nova
			 ON DUPLICATE KEY UPDATE posicao = nova.posicao`,
			pos.Topico, pos.Particao, pos.Posicao); err != nil {
			return nil, err
		}
	}
	return map[string]any{}, nil
}

// carregarLeitura devolve as projeções dos tipos pedidos e todas as posições. Os tipos vão como ? (nunca no SQL).
func carregarLeitura(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.CarregarParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	out := acessobd.CarregarResultado{Projecoes: []acessobd.Projecao{}, Posicoes: []acessobd.PosicaoTopico{}}
	if len(p.Tipos) > 0 {
		args := make([]any, 0, len(p.Tipos))
		marcas := make([]string, 0, len(p.Tipos))
		for _, t := range p.Tipos {
			if !tiposProjecao[t] {
				return nil, ErrValidacao
			}
			args = append(args, t)
			marcas = append(marcas, "?")
		}
		linhas, err := tx.QueryContext(ctx,
			`SELECT tipo, chave, dados, atualizado_em FROM leitura.projecao WHERE tipo IN (`+strings.Join(marcas, ",")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for linhas.Next() {
			var pr acessobd.Projecao
			var dados []byte
			if err := linhas.Scan(&pr.Tipo, &pr.Chave, &dados, &pr.AtualizadoEm); err != nil {
				linhas.Close()
				return nil, err
			}
			pr.Dados = dados
			out.Projecoes = append(out.Projecoes, pr)
		}
		linhas.Close()
	}
	linhas, err := tx.QueryContext(ctx, `SELECT topico, particao, posicao FROM leitura.posicao_topico ORDER BY topico, particao`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	for linhas.Next() {
		var pos acessobd.PosicaoTopico
		if err := linhas.Scan(&pos.Topico, &pos.Particao, &pos.Posicao); err != nil {
			return nil, err
		}
		out.Posicoes = append(out.Posicoes, pos)
	}
	return out, linhas.Err()
}

func obterUtilizador(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.UtilizadorParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	var u acessobd.Utilizador
	err := tx.QueryRowContext(ctx,
		`SELECT utilizador, hash_palavra_passe, papel, ativo, criado_em FROM leitura.utilizador WHERE utilizador = ?`,
		p.Utilizador).Scan(&u.Utilizador, &u.HashPalavraPasse, &u.Papel, &u.Ativo, &u.CriadoEm)
	if err != nil {
		return nil, semLinhas(err)
	}
	return u, nil
}

// criarUtilizador cria um utilizador. A data de criação vem da base de dados (UTC).
func criarUtilizador(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.CriarUtilizadorParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.Utilizador == "" || p.Hash == "" || (p.Papel != "GESTOR" && p.Papel != "CONSULTA") {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO leitura.utilizador (utilizador, hash_palavra_passe, papel, ativo, criado_em) VALUES (?, ?, ?, TRUE, UTC_TIMESTAMP(3))`,
		p.Utilizador, p.Hash, p.Papel); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

func contarUtilizadores(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM leitura.utilizador`).Scan(&n); err != nil {
		return nil, err
	}
	return acessobd.ContagemResultado{N: n}, nil
}

// criarSessao cria uma sessão. Só o hash do token chega aqui; o token em claro fica com o C0 e com o browser.
func criarSessao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.CriarSessaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if len(p.TokenHash) != 64 || p.Utilizador == "" {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO leitura.sessao (token_hash, utilizador, criada_em, ultimo_acesso_em, expira_em, terminada)
		 VALUES (?, ?, UTC_TIMESTAMP(3), UTC_TIMESTAMP(3), ?, FALSE)`,
		p.TokenHash, p.Utilizador, p.ExpiraEm.UTC()); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// tocarSessao renova uma sessão ativa. A linha fica bloqueada (FOR UPDATE) até ao fim da transação, para que
// duas renovações ao mesmo tempo não se atropelem.
func tocarSessao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.TocarSessaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	var s acessobd.Sessao
	err := tx.QueryRowContext(ctx,
		`SELECT token_hash, utilizador, criada_em, ultimo_acesso_em, expira_em, terminada
		   FROM leitura.sessao WHERE token_hash = ? FOR UPDATE`, p.TokenHash).
		Scan(&s.TokenHash, &s.Utilizador, &s.CriadaEm, &s.UltimoAcessoEm, &s.ExpiraEm, &s.Terminada)
	if err != nil {
		return nil, semLinhas(err)
	}
	if s.Terminada || !s.ExpiraEm.After(p.Agora.UTC()) {
		return nil, ErrNaoEncontrado
	}
	s.UltimoAcessoEm = p.Agora.UTC()
	s.ExpiraEm = p.NovaExpiracao.UTC()
	if _, err := tx.ExecContext(ctx,
		`UPDATE leitura.sessao SET ultimo_acesso_em = ?, expira_em = ? WHERE token_hash = ?`,
		s.UltimoAcessoEm, s.ExpiraEm, p.TokenHash); err != nil {
		return nil, err
	}
	return s, nil
}

func terminarSessao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.TokenParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	r, err := tx.ExecContext(ctx, `UPDATE leitura.sessao SET terminada = TRUE WHERE token_hash = ?`, p.TokenHash)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrNaoEncontrado
	}
	return map[string]any{}, nil
}

// registarAuditoria grava o comando antes de ser executado; concluir_auditoria fecha o registo com o resultado.
func registarAuditoria(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.RegistarAuditoriaParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.CorrelacaoID == "" || p.Utilizador == "" || p.Comando == "" || !json.Valid(p.Parametros) {
		return nil, ErrValidacao
	}
	r, err := tx.ExecContext(ctx,
		`INSERT INTO leitura.auditoria_comando (correlacao_id, utilizador, comando, parametros, em) VALUES (?, ?, ?, ?, UTC_TIMESTAMP(3))`,
		p.CorrelacaoID, p.Utilizador, p.Comando, string(p.Parametros))
	if err != nil {
		return nil, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return nil, err
	}
	return acessobd.AuditoriaResultado{AuditoriaID: id}, nil
}

// concluirAuditoria fecha o registo ainda aberto (sucesso ainda nulo) com o resultado. Erro longo é cortado.
func concluirAuditoria(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ConcluirAuditoriaParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if r := []rune(p.Erro); len(r) > 500 {
		p.Erro = string(r[:500]) // corta por caracteres, para não partir um UTF-8
	}
	r, err := tx.ExecContext(ctx,
		`UPDATE leitura.auditoria_comando SET sucesso = ?, erro = ? WHERE correlacao_id = ? AND sucesso IS NULL`,
		p.Sucesso, p.Erro, p.CorrelacaoID)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrNaoEncontrado
	}
	return map[string]any{}, nil
}
