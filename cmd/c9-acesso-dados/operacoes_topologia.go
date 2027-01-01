package main

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C3 sobre o esquema topologia. Gravar cria (versão 1) ou edita com controlo de versão otimista:
// o UPDATE só acontece se a versão na base de dados for a que quem grava viu.
func init() {
	registar(Operacao{Nome: "topologia.listar", Esquemas: []string{"topologia"}, SoLeitura: true, Executar: listarTopologia})
	registar(Operacao{Nome: "topologia.esta_vazia", Esquemas: []string{"topologia"}, SoLeitura: true, Executar: estaVazia})
	registar(Operacao{Nome: "topologia.gravar_parque", Esquemas: []string{"topologia"}, Executar: gravarParque})
	registar(Operacao{Nome: "topologia.gravar_espaco", Esquemas: []string{"topologia"}, Executar: gravarEspaco})
	registar(Operacao{Nome: "topologia.gravar_fonte", Esquemas: []string{"topologia"}, Executar: gravarFonte})
	registar(Operacao{Nome: "topologia.gravar_atuador", Esquemas: []string{"topologia"}, Executar: gravarAtuador})
	registar(Operacao{Nome: "topologia.remover_elemento", Esquemas: []string{"topologia"}, Executar: removerElemento})
	registar(Operacao{Nome: "topologia.atribuicoes_ativas_no_espaco", Esquemas: []string{"topologia", "alocacao"}, SoLeitura: true, Executar: atribuicoesAtivas})
}

// falhaGravacao traduz os erros de referência e de chave: referência inexistente é INVALIDO; o resto segue
// o mapeamento geral (chave duplicada → DUPLICADO, CHECK → CONFLITO).
func falhaGravacao(err error) error {
	if numeroMySQL(err) == mysqlChaveEstrangeira {
		return ErrValidacao
	}
	return err
}

// gravarComVersao faz o INSERT (versão esperada 0) ou o UPDATE condicionado à versão (versão esperada > 0).
// Se nenhuma linha for afetada na edição, a versão mudou entretanto: CONFLITO.
func gravarComVersao(ctx context.Context, tx *sql.Tx, versaoEsperada int, insert func() error, update func() (int64, error)) (int, error) {
	if versaoEsperada == 0 {
		if err := insert(); err != nil {
			return 0, falhaGravacao(err)
		}
		return 1, nil
	}
	n, err := update()
	if err != nil {
		return 0, falhaGravacao(err)
	}
	if n == 0 {
		return 0, ErrConflito
	}
	return versaoEsperada + 1, nil
}

func listarTopologia(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	out := acessobd.TopologiaCompleta{Espacos: []acessobd.EspacoTopologia{}, Fontes: []acessobd.FonteTopologia{},
		Atuadores: []acessobd.AtuadorTopologia{}, Vias: []acessobd.ViaTopologia{}}

	var p acessobd.ParqueTopologia
	err := tx.QueryRowContext(ctx, `SELECT parque_id, designacao, capacidade_viaturas, versao FROM topologia.parque LIMIT 1`).
		Scan(&p.ParqueID, &p.Designacao, &p.CapacidadeViaturas, &p.Versao)
	if err == nil {
		out.Parque = &p
	} else if err != sql.ErrNoRows {
		return nil, err
	}

	linhas, err := tx.QueryContext(ctx,
		`SELECT espaco_id, tipo, designacao, zona, capacidade, comprimento_max_m, tipos_viatura, estado_operacional, versao
		   FROM topologia.espaco ORDER BY espaco_id`)
	if err != nil {
		return nil, err
	}
	for linhas.Next() {
		var e acessobd.EspacoTopologia
		var comp sql.NullFloat64
		var tipos []byte
		var zona, designacao sql.NullString
		if err := linhas.Scan(&e.EspacoID, &e.Tipo, &designacao, &zona, &e.Capacidade, &comp, &tipos, &e.EstadoOperacional, &e.Versao); err != nil {
			linhas.Close()
			return nil, err
		}
		e.Designacao, e.Zona = designacao.String, zona.String
		if comp.Valid {
			c := comp.Float64
			e.ComprimentoMaxM = &c
		}
		if len(tipos) > 0 {
			if err := json.Unmarshal(tipos, &e.TiposViatura); err != nil {
				linhas.Close()
				return nil, err
			}
		}
		out.Espacos = append(out.Espacos, e)
	}
	linhas.Close()

	linhas, err = tx.QueryContext(ctx,
		`SELECT fonte_id, tipo_fonte, espaco_id, ativa, identificador_externo, versao FROM topologia.fonte ORDER BY fonte_id`)
	if err != nil {
		return nil, err
	}
	for linhas.Next() {
		var f acessobd.FonteTopologia
		var ext sql.NullString
		if err := linhas.Scan(&f.FonteID, &f.TipoFonte, &f.EspacoID, &f.Ativa, &ext, &f.Versao); err != nil {
			linhas.Close()
			return nil, err
		}
		if ext.Valid {
			s := ext.String
			f.IdentificadorExterno = &s
		}
		out.Fontes = append(out.Fontes, f)
	}
	linhas.Close()

	linhas, err = tx.QueryContext(ctx,
		`SELECT atuador_id, tipo, espaco_id, endereco, ativo, versao FROM topologia.atuador ORDER BY atuador_id`)
	if err != nil {
		return nil, err
	}
	for linhas.Next() {
		var a acessobd.AtuadorTopologia
		var end sql.NullString
		if err := linhas.Scan(&a.AtuadorID, &a.Tipo, &a.EspacoID, &end, &a.Ativo, &a.Versao); err != nil {
			linhas.Close()
			return nil, err
		}
		if end.Valid {
			s := end.String
			a.Endereco = &s
		}
		out.Atuadores = append(out.Atuadores, a)
	}
	linhas.Close()

	linhas, err = tx.QueryContext(ctx,
		`SELECT via_id, origem_espaco_id, destino_espaco_id, comprimento_m, sentido, versao FROM topologia.via ORDER BY via_id`)
	if err != nil {
		return nil, err
	}
	for linhas.Next() {
		var v acessobd.ViaTopologia
		var comp sql.NullFloat64
		if err := linhas.Scan(&v.ViaID, &v.OrigemEspacoID, &v.DestinoEspacoID, &comp, &v.Sentido, &v.Versao); err != nil {
			linhas.Close()
			return nil, err
		}
		if comp.Valid {
			c := comp.Float64
			v.ComprimentoM = &c
		}
		out.Vias = append(out.Vias, v)
	}
	linhas.Close()
	return out, nil
}

func estaVazia(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM topologia.espaco`).Scan(&n); err != nil {
		return nil, err
	}
	return acessobd.VaziaResultado{Vazia: n == 0}, nil
}

func gravarParque(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ParqueTopologia
	var g acessobd.GravarParams
	if err := lerParams(params, &g); err != nil || json.Unmarshal(g.Elemento, &p) != nil || p.ParqueID == "" {
		return nil, ErrValidacao
	}
	versao, err := gravarComVersao(ctx, tx, g.VersaoEsperada,
		func() error {
			_, err := tx.ExecContext(ctx, `INSERT INTO topologia.parque (parque_id, designacao, capacidade_viaturas, versao) VALUES (?, ?, ?, 1)`,
				p.ParqueID, p.Designacao, p.CapacidadeViaturas)
			return err
		},
		func() (int64, error) {
			r, err := tx.ExecContext(ctx, `UPDATE topologia.parque SET designacao = ?, capacidade_viaturas = ?, versao = versao + 1 WHERE parque_id = ? AND versao = ?`,
				p.Designacao, p.CapacidadeViaturas, p.ParqueID, g.VersaoEsperada)
			if err != nil {
				return 0, err
			}
			return r.RowsAffected()
		})
	if err != nil {
		return nil, err
	}
	p.Versao = versao
	return p, nil
}

func gravarEspaco(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var e acessobd.EspacoTopologia
	var g acessobd.GravarParams
	if err := lerParams(params, &g); err != nil || json.Unmarshal(g.Elemento, &e) != nil || e.EspacoID == "" {
		return nil, ErrValidacao
	}
	var tipos any
	if e.TiposViatura != nil {
		b, err := json.Marshal(e.TiposViatura)
		if err != nil {
			return nil, ErrValidacao
		}
		tipos = b
	}
	var comp any
	if e.ComprimentoMaxM != nil {
		comp = *e.ComprimentoMaxM
	}
	versao, err := gravarComVersao(ctx, tx, g.VersaoEsperada,
		func() error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO topologia.espaco (espaco_id, tipo, designacao, zona, capacidade, comprimento_max_m, tipos_viatura, estado_operacional, versao)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
				e.EspacoID, string(e.Tipo), e.Designacao, e.Zona, e.Capacidade, comp, tipos, string(e.EstadoOperacional))
			return err
		},
		func() (int64, error) {
			r, err := tx.ExecContext(ctx,
				`UPDATE topologia.espaco SET tipo = ?, designacao = ?, zona = ?, capacidade = ?, comprimento_max_m = ?, tipos_viatura = ?,
				        estado_operacional = ?, versao = versao + 1
				  WHERE espaco_id = ? AND versao = ?`,
				string(e.Tipo), e.Designacao, e.Zona, e.Capacidade, comp, tipos, string(e.EstadoOperacional), e.EspacoID, g.VersaoEsperada)
			if err != nil {
				return 0, err
			}
			return r.RowsAffected()
		})
	if err != nil {
		return nil, err
	}
	e.Versao = versao
	return e, nil
}

func gravarFonte(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var f acessobd.FonteTopologia
	var g acessobd.GravarParams
	if err := lerParams(params, &g); err != nil || json.Unmarshal(g.Elemento, &f) != nil || f.FonteID == "" {
		return nil, ErrValidacao
	}
	var ext any
	if f.IdentificadorExterno != nil {
		ext = *f.IdentificadorExterno
	}
	versao, err := gravarComVersao(ctx, tx, g.VersaoEsperada,
		func() error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO topologia.fonte (fonte_id, tipo_fonte, espaco_id, ativa, identificador_externo, versao) VALUES (?, ?, ?, ?, ?, 1)`,
				f.FonteID, string(f.TipoFonte), f.EspacoID, f.Ativa, ext)
			return err
		},
		func() (int64, error) {
			r, err := tx.ExecContext(ctx,
				`UPDATE topologia.fonte SET tipo_fonte = ?, espaco_id = ?, ativa = ?, identificador_externo = ?, versao = versao + 1
				  WHERE fonte_id = ? AND versao = ?`,
				string(f.TipoFonte), f.EspacoID, f.Ativa, ext, f.FonteID, g.VersaoEsperada)
			if err != nil {
				return 0, err
			}
			return r.RowsAffected()
		})
	if err != nil {
		return nil, err
	}
	f.Versao = versao
	return f, nil
}

func gravarAtuador(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var a acessobd.AtuadorTopologia
	var g acessobd.GravarParams
	if err := lerParams(params, &g); err != nil || json.Unmarshal(g.Elemento, &a) != nil || a.AtuadorID == "" {
		return nil, ErrValidacao
	}
	if a.Tipo == "" {
		a.Tipo = mensagens.AtuadorSinalizacao
	}
	var end any
	if a.Endereco != nil {
		end = *a.Endereco
	}
	versao, err := gravarComVersao(ctx, tx, g.VersaoEsperada,
		func() error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO topologia.atuador (atuador_id, tipo, espaco_id, endereco, ativo, versao) VALUES (?, ?, ?, ?, ?, 1)`,
				a.AtuadorID, string(a.Tipo), a.EspacoID, end, a.Ativo)
			return err
		},
		func() (int64, error) {
			r, err := tx.ExecContext(ctx,
				`UPDATE topologia.atuador SET tipo = ?, espaco_id = ?, endereco = ?, ativo = ?, versao = versao + 1
				  WHERE atuador_id = ? AND versao = ?`,
				string(a.Tipo), a.EspacoID, end, a.Ativo, a.AtuadorID, g.VersaoEsperada)
			if err != nil {
				return 0, err
			}
			return r.RowsAffected()
		})
	if err != nil {
		return nil, err
	}
	a.Versao = versao
	return a, nil
}

// removerElemento apaga um elemento na versão indicada. Se ainda tiver ligações (chave estrangeira), é CONFLITO.
func removerElemento(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.RemoverParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	// A tabela e a coluna vêm de uma lista fechada, nunca do pedido.
	var tabela, coluna string
	switch p.Tipo {
	case mensagens.ElementoParque:
		tabela, coluna = "topologia.parque", "parque_id"
	case mensagens.ElementoEspaco:
		tabela, coluna = "topologia.espaco", "espaco_id"
	case mensagens.ElementoFonte:
		tabela, coluna = "topologia.fonte", "fonte_id"
	case mensagens.ElementoAtuador:
		tabela, coluna = "topologia.atuador", "atuador_id"
	case mensagens.ElementoVia:
		tabela, coluna = "topologia.via", "via_id"
	default:
		return nil, ErrValidacao
	}
	r, err := tx.ExecContext(ctx, "DELETE FROM "+tabela+" WHERE "+coluna+" = ? AND versao = ?", p.ID, p.VersaoEsperada)
	if err != nil {
		if numeroMySQL(err) == mysqlFilhosExistem {
			return nil, ErrConflito
		}
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrConflito
	}
	return map[string]any{}, nil
}

// atribuicoesAtivas conta as atribuições que ainda ocupam um espaço (propostas, ativas ou em curso).
func atribuicoesAtivas(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.IdParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	var n int64
	err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM alocacao.atribuicao WHERE espaco_id = ? AND estado IN ('PROPOSTA', 'ATIVA', 'EM_CURSO')`,
		p.EspacoID).Scan(&n)
	if err != nil {
		return nil, err
	}
	return acessobd.ContagemResultado{N: n}, nil
}
