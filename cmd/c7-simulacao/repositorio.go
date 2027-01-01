package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Estados de um cenário (simulacao.cenario.estado).
const (
	estadoCriado     = "CRIADO"
	estadoEmExecucao = "EM_EXECUCAO"
	estadoConcluido  = "CONCLUIDO"
	estadoFalhado    = "FALHADO"
)

// maxCenariosListados limita a lista do Gestor aos mais recentes.
const maxCenariosListados = 100

var (
	errNaoEncontrado = errors.New("não encontrado")
	errConflito      = errors.New("conflito")
)

// Posicoes são as últimas posições lidas por tópico e partição: a versão dos dados da fotografia (RNF11).
type Posicoes map[string]map[int32]int64

// Referencia é uma fotografia guardada (simulacao.cenario_referencia). Nas listas vem sem a fotografia.
type Referencia struct {
	ReferenciaID string     `json:"referencia_id"`
	Nome         string     `json:"nome"`
	CriadaEm     time.Time  `json:"criada_em"`
	Fotografia   Fotografia `json:"-"`
	Posicoes     Posicoes   `json:"-"`
}

// Resultado é uma execução concluída. Metricas é tudo o que se guarda em resultado.resultados.
type Resultado struct {
	ResultadoID int64              `json:"resultado_id"`
	Metricas    map[string]float64 `json:"metricas"`
	Comparacao  map[string]float64 `json:"comparacao"` // calculada a pedido, não gravada
	ConcluidoEm time.Time          `json:"concluido_em"`
}

// Cenario é uma versão de um cenário (simulacao.cenario), com o último resultado, se já foi executado.
type Cenario struct {
	CenarioID    string     `json:"cenario_id"`
	Nome         string     `json:"nome"`
	Versao       int        `json:"versao"`
	ReferenciaID string     `json:"referencia_id"`
	Semente      int64      `json:"semente"`
	Parametros   Parametros `json:"parametros"`
	Estado       string     `json:"estado"`
	CriadoPor    string     `json:"criado_por"`
	CriadoEm     time.Time  `json:"criado_em"`
	Resultado    *Resultado `json:"resultado"`
}

// Repositorio guarda referências, cenários e resultados. O RepositorioMySQL cumpre-o; os testes usam um em memória.
type Repositorio interface {
	GravarReferencia(ctx context.Context, r Referencia) error
	ObterReferencia(ctx context.Context, id string) (Referencia, error)
	ListarReferencias(ctx context.Context) ([]Referencia, error)
	GravarCenario(ctx context.Context, c Cenario) error
	ObterCenario(ctx context.Context, id string) (Cenario, error)
	// ListarCenarios devolve os mais recentes primeiro; com referenciaID, só os dessa referência.
	ListarCenarios(ctx context.Context, referenciaID string) ([]Cenario, error)
	// UltimaVersao devolve a maior versão da família de cenários com este identificador de base.
	UltimaVersao(ctx context.Context, base string) (int, error)
	// IniciarExecucao passa o cenário a EM_EXECUCAO; errConflito se já lá estiver.
	IniciarExecucao(ctx context.Context, id string) error
	ConcluirExecucao(ctx context.Context, id string, posicoes Posicoes, metricas map[string]float64, em time.Time) (int64, error)
	FalharExecucao(ctx context.Context, id string) error
	// FalharInterrompidas passa a FALHADO o que ficou EM_EXECUCAO quando o serviço parou.
	FalharInterrompidas(ctx context.Context) (int64, error)
}

// RepositorioMySQL fala diretamente com a instância de simulação, com o utilizador c7 (RNF10). O C7 não tem
// credenciais da instância operacional nem usa o C9.
type RepositorioMySQL struct{ db *sql.DB }

// NovoRepositorioMySQL abre a ligação e confirma que a base de dados responde.
func NovoRepositorioMySQL(ctx context.Context, dsn string) (*RepositorioMySQL, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir a base de dados de simulação: %w", err)
	}
	db.SetMaxOpenConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ligar à base de dados de simulação: %w", err)
	}
	return &RepositorioMySQL{db: db}, nil
}

// Fechar liberta as ligações.
func (r *RepositorioMySQL) Fechar() { r.db.Close() }

func (r *RepositorioMySQL) GravarReferencia(ctx context.Context, ref Referencia) error {
	foto, err := json.Marshal(ref.Fotografia)
	if err != nil {
		return err
	}
	pos, err := json.Marshal(ref.Posicoes)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO simulacao.cenario_referencia (referencia_id, nome, fotografia, posicoes_lidas, criada_em)
		VALUES (?, ?, ?, ?, ?)`, ref.ReferenciaID, ref.Nome, string(foto), string(pos), ref.CriadaEm)
	return traduzir(err)
}

func (r *RepositorioMySQL) ObterReferencia(ctx context.Context, id string) (Referencia, error) {
	ref := Referencia{ReferenciaID: id}
	var foto, pos []byte
	err := r.db.QueryRowContext(ctx, `SELECT nome, fotografia, posicoes_lidas, criada_em FROM simulacao.cenario_referencia
		WHERE referencia_id = ?`, id).Scan(&ref.Nome, &foto, &pos, &ref.CriadaEm)
	if err != nil {
		return ref, traduzir(err)
	}
	if err := json.Unmarshal(foto, &ref.Fotografia); err != nil {
		return ref, fmt.Errorf("fotografia da referência %s: %w", id, err)
	}
	if err := json.Unmarshal(pos, &ref.Posicoes); err != nil {
		return ref, fmt.Errorf("posições da referência %s: %w", id, err)
	}
	return ref, nil
}

func (r *RepositorioMySQL) ListarReferencias(ctx context.Context) ([]Referencia, error) {
	linhas, err := r.db.QueryContext(ctx, `SELECT referencia_id, nome, criada_em FROM simulacao.cenario_referencia
		ORDER BY criada_em DESC, referencia_id DESC LIMIT ?`, maxCenariosListados)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []Referencia{}
	for linhas.Next() {
		var ref Referencia
		if err := linhas.Scan(&ref.ReferenciaID, &ref.Nome, &ref.CriadaEm); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, linhas.Err()
}

func (r *RepositorioMySQL) GravarCenario(ctx context.Context, c Cenario) error {
	p, err := json.Marshal(c.Parametros)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO simulacao.cenario
		(cenario_id, nome, semente, parametros, criado_em, versao, referencia_id, estado, criado_por) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.CenarioID, c.Nome, c.Semente, string(p), c.CriadoEm, c.Versao, c.ReferenciaID, c.Estado, c.CriadoPor)
	return traduzir(err)
}

const consultaCenarios = `SELECT c.cenario_id, c.nome, c.versao, IFNULL(c.referencia_id, ''), c.semente, c.parametros, c.estado,
	IFNULL(c.criado_por, ''), c.criado_em, r.resultado_id, r.resultados, r.concluido_em
	FROM simulacao.cenario c
	LEFT JOIN simulacao.resultado r ON r.resultado_id = (SELECT MAX(x.resultado_id) FROM simulacao.resultado x WHERE x.cenario_id = c.cenario_id) `

func (r *RepositorioMySQL) ObterCenario(ctx context.Context, id string) (Cenario, error) {
	lista, err := r.lerCenarios(ctx, consultaCenarios+`WHERE c.cenario_id = ?`, id)
	if err != nil {
		return Cenario{}, err
	}
	if len(lista) == 0 {
		return Cenario{}, errNaoEncontrado
	}
	return lista[0], nil
}

func (r *RepositorioMySQL) ListarCenarios(ctx context.Context, referenciaID string) ([]Cenario, error) {
	return r.lerCenarios(ctx, consultaCenarios+`WHERE ? IN ('', c.referencia_id) ORDER BY c.criado_em DESC, c.cenario_id DESC LIMIT ?`,
		referenciaID, maxCenariosListados)
}

func (r *RepositorioMySQL) lerCenarios(ctx context.Context, consulta string, args ...any) ([]Cenario, error) {
	linhas, err := r.db.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []Cenario{}
	for linhas.Next() {
		var c Cenario
		var p, res []byte
		var resID sql.NullInt64
		var em sql.NullTime
		if err := linhas.Scan(&c.CenarioID, &c.Nome, &c.Versao, &c.ReferenciaID, &c.Semente, &p, &c.Estado, &c.CriadoPor, &c.CriadoEm,
			&resID, &res, &em); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(p, &c.Parametros); err != nil {
			return nil, fmt.Errorf("parâmetros do cenário %s: %w", c.CenarioID, err)
		}
		if resID.Valid {
			c.Resultado = &Resultado{ResultadoID: resID.Int64, ConcluidoEm: em.Time}
			if err := json.Unmarshal(res, &c.Resultado.Metricas); err != nil {
				return nil, fmt.Errorf("resultado %d: %w", resID.Int64, err)
			}
		}
		out = append(out, c)
	}
	return out, linhas.Err()
}

func (r *RepositorioMySQL) UltimaVersao(ctx context.Context, base string) (int, error) {
	var v sql.NullInt64
	// SUBSTRING_INDEX em vez de LIKE: um "_" ou "%" no identificador não serve de máscara.
	err := r.db.QueryRowContext(ctx, `SELECT MAX(versao) FROM simulacao.cenario WHERE cenario_id = ? OR SUBSTRING_INDEX(cenario_id, '-v', 1) = ?`,
		base, base).Scan(&v)
	return int(v.Int64), err
}

func (r *RepositorioMySQL) IniciarExecucao(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE simulacao.cenario SET estado = 'EM_EXECUCAO' WHERE cenario_id = ? AND estado <> 'EM_EXECUCAO'`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	if _, err := r.ObterCenario(ctx, id); err != nil {
		return err
	}
	return errConflito
}

func (r *RepositorioMySQL) ConcluirExecucao(ctx context.Context, id string, posicoes Posicoes, metricas map[string]float64, em time.Time) (int64, error) {
	pos, err := json.Marshal(posicoes)
	if err != nil {
		return 0, err
	}
	res, err := json.Marshal(metricas)
	if err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ins, err := tx.ExecContext(ctx, `INSERT INTO simulacao.resultado (cenario_id, posicoes_lidas, resultados, concluido_em) VALUES (?, ?, ?, ?)`,
		id, string(pos), string(res), em)
	if err != nil {
		return 0, err
	}
	n, err := ins.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE simulacao.cenario SET estado = 'CONCLUIDO' WHERE cenario_id = ?`, id); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

func (r *RepositorioMySQL) FalharExecucao(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE simulacao.cenario SET estado = 'FALHADO' WHERE cenario_id = ? AND estado = 'EM_EXECUCAO'`, id)
	return err
}

func (r *RepositorioMySQL) FalharInterrompidas(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE simulacao.cenario SET estado = 'FALHADO' WHERE estado = 'EM_EXECUCAO'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// traduzir troca os erros esperados pelos do pacote.
func traduzir(err error) error {
	var m *mysql.MySQLError
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return errNaoEncontrado
	case errors.As(err, &m) && m.Number == 1062: // chave repetida
		return errConflito
	}
	return err
}
