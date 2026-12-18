package main

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Operações do C2 sobre o esquema estado_virtual.
func init() {
	registar(Operacao{Nome: "estado.registar_transicao", Esquemas: []string{"estado_virtual"}, Executar: registarTransicao})
	registar(Operacao{Nome: "estado.obter_espacos", Esquemas: []string{"estado_virtual"}, SoLeitura: true, Executar: obterEspacos})
	registar(Operacao{Nome: "estado.obter_parque", Esquemas: []string{"estado_virtual"}, SoLeitura: true, Executar: obterParque})
	registar(Operacao{Nome: "estado.iniciar_parque", Esquemas: []string{"estado_virtual"}, Executar: iniciarParque})
	registar(Operacao{Nome: "estado.obter_posicoes", Esquemas: []string{"estado_virtual"}, SoLeitura: true, Executar: obterPosicoes})
	registar(Operacao{Nome: "estado.atualizar_sincronizacao", Esquemas: []string{"estado_virtual"}, Executar: atualizarSincronizacao})
	registar(Operacao{Nome: "estado.obter_sincronizacao", Esquemas: []string{"estado_virtual"}, SoLeitura: true, Executar: obterSincronizacao})
	registar(Operacao{Nome: "estado.limpar_projecao", Esquemas: []string{"estado_virtual"}, Executar: limparProjecao})
}

// registarTransicao grava um evento validado e, se for aplicado, muda o estado do espaço e o contador do parque.
// Tudo numa transação: se o parque ultrapassar a capacidade, o evento também não fica gravado.
func registarTransicao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.TransicaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	ev := p.Evento
	if ev.EventoID == "" || ev.EspacoID == "" {
		return nil, ErrValidacao
	}

	// 1. Evento processado. Um evento repetido bate na chave primária: o executor responde DUPLICADO.
	var estado, viatura any
	if ev.Estado != "" {
		estado = string(ev.Estado)
	}
	if ev.ViaturaID != nil {
		viatura = *ev.ViaturaID
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO estado_virtual.evento_processado
		   (evento_id, fonte_id, espaco_id, viatura_id, tipo_evento, estado, ts_evento, recebido_em, aplicado, topico, particao, posicao)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.EventoID, ev.FonteID, ev.EspacoID, viatura, string(ev.TipoEvento), estado,
		ev.Timestamp.UTC(), ev.RecebidoEm.UTC(), p.Aplicado, p.Topico, p.Particao, p.Posicao)
	if err != nil {
		return nil, err
	}

	// 2. Estado do espaço: só muda se a última alteração conhecida for a esperada (controlo de concorrência).
	if p.Aplicado && p.EstadoNovo != nil {
		var esperado any
		if p.UltimoEventoIDEsperado != nil {
			esperado = *p.UltimoEventoIDEsperado
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE estado_virtual.estado_espaco
			    SET estado_atual = ?, ultimo_evento_id = ?, ultimo_evento_em = ?
			  WHERE espaco_id = ? AND ultimo_evento_id <=> ?`,
			string(*p.EstadoNovo), ev.EventoID, ev.Timestamp.UTC(), ev.EspacoID, esperado)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var existe int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM estado_virtual.estado_espaco WHERE espaco_id = ?`, ev.EspacoID).Scan(&existe); err != nil {
				return nil, err
			}
			if existe > 0 {
				return nil, ErrConflito
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO estado_virtual.estado_espaco (espaco_id, estado_atual, ultimo_evento_id, ultimo_evento_em) VALUES (?, ?, ?, ?)`,
				ev.EspacoID, string(*p.EstadoNovo), ev.EventoID, ev.Timestamp.UTC()); err != nil {
				return nil, err
			}
		}
	}

	// 3. Ocupação do parque. Ultrapassar a capacidade viola o CHECK do MySQL (3819), que o executor traduz em CONFLITO.
	if p.Parque != nil {
		res, err := tx.ExecContext(ctx,
			`UPDATE estado_virtual.ocupacao_parque
			    SET ocupados = ocupados + ?, ultimo_evento_id = ?, ultimo_evento_em = ?
			  WHERE parque_id = ?`,
			p.Parque.Delta, ev.EventoID, ev.Timestamp.UTC(), p.Parque.ParqueID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil, ErrNaoEncontrado
		}
	}

	// 4. Sincronização da fonte: o evento prova que a fonte está viva.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO estado_virtual.sincronizacao_fonte (fonte_id, espaco_id, ultimo_evento_em, sync_status)
		 VALUES (?, ?, ?, 'SINCRONIZADO') AS nova
		 ON DUPLICATE KEY UPDATE
		   ultimo_evento_em = GREATEST(COALESCE(sincronizacao_fonte.ultimo_evento_em, nova.ultimo_evento_em), nova.ultimo_evento_em),
		   sync_status = 'SINCRONIZADO'`,
		ev.FonteID, ev.EspacoID, ev.Timestamp.UTC()); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// rankSync ordena os estados de sincronização do pior para o melhor, para escolher o pior de um espaço.
func rankSync(s mensagens.SyncStatus) int {
	switch s {
	case mensagens.SincIndisponivel:
		return 2
	case mensagens.SincDesatualizado:
		return 1
	}
	return 0
}

// obterEspacos devolve o estado de cada espaço. O sync_status é o pior das fontes do espaço; sem fontes
// registadas, o espaço é INDISPONIVEL (ainda não se sabe se está sincronizado).
func obterEspacos(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	piores := map[string]mensagens.SyncStatus{}
	fontes, err := tx.QueryContext(ctx, `SELECT espaco_id, sync_status FROM estado_virtual.sincronizacao_fonte`)
	if err != nil {
		return nil, err
	}
	for fontes.Next() {
		var espaco string
		var sync mensagens.SyncStatus
		if err := fontes.Scan(&espaco, &sync); err != nil {
			fontes.Close()
			return nil, err
		}
		if atual, ok := piores[espaco]; !ok || rankSync(sync) > rankSync(atual) {
			piores[espaco] = sync
		}
	}
	fontes.Close()

	linhas, err := tx.QueryContext(ctx,
		`SELECT espaco_id, estado_atual, ultimo_evento_id, ultimo_evento_em, atualizado_em
		   FROM estado_virtual.estado_espaco ORDER BY espaco_id`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []mensagens.EstadoEspacoMsg{}
	for linhas.Next() {
		var m mensagens.EstadoEspacoMsg
		var ultimoID sql.NullString
		var ultimoEm sql.NullTime
		if err := linhas.Scan(&m.EspacoID, &m.Estado, &ultimoID, &ultimoEm, &m.AlteradoEm); err != nil {
			return nil, err
		}
		if ultimoID.Valid {
			s := ultimoID.String
			m.UltimoEventoID = &s
		}
		if ultimoEm.Valid {
			t := ultimoEm.Time
			m.UltimoEventoEm = &t
		}
		sync, ok := piores[m.EspacoID]
		if !ok {
			sync = mensagens.SincIndisponivel
		}
		m.SyncStatus = sync
		out = append(out, m)
	}
	return out, linhas.Err()
}

// obterParque devolve a ocupação de um parque, ou NAO_ENCONTRADO.
func obterParque(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.ParqueParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	var m mensagens.EstadoParqueMsg
	err := tx.QueryRowContext(ctx,
		`SELECT parque_id, ocupados, capacidade, atualizado_em FROM estado_virtual.ocupacao_parque WHERE parque_id = ?`,
		p.ParqueID).Scan(&m.ParqueID, &m.Ocupados, &m.Capacidade, &m.AlteradoEm)
	if err != nil {
		return nil, semLinhas(err)
	}
	return m, nil
}

// iniciarParque cria o parque ou muda a sua capacidade, sem mexer na ocupação atual.
// Baixar a capacidade abaixo da ocupação viola o CHECK e é CONFLITO.
func iniciarParque(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.IniciarParqueParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.ParqueID == "" || p.Capacidade < 1 {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO estado_virtual.ocupacao_parque (parque_id, ocupados, capacidade) VALUES (?, 0, ?) AS nova
		 ON DUPLICATE KEY UPDATE capacidade = nova.capacidade`,
		p.ParqueID, p.Capacidade); err != nil {
		return nil, err
	}
	return obterParque(ctx, tx, params)
}

// obterPosicoes devolve, por partição, a última posição processada de um tópico.
func obterPosicoes(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.TopicoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	linhas, err := tx.QueryContext(ctx,
		`SELECT particao, MAX(posicao) FROM estado_virtual.evento_processado WHERE topico = ? GROUP BY particao`, p.Topico)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := map[int32]int64{}
	for linhas.Next() {
		var particao int32
		var posicao int64
		if err := linhas.Scan(&particao, &posicao); err != nil {
			return nil, err
		}
		out[particao] = posicao
	}
	return out, linhas.Err()
}

// atualizarSincronizacao muda o estado de sincronização de uma fonte num espaço (cria a ligação se não existir).
func atualizarSincronizacao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.SincronizacaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.FonteID == "" || p.EspacoID == "" || !p.SyncStatus.Valido() {
		return nil, ErrValidacao
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO estado_virtual.sincronizacao_fonte (fonte_id, espaco_id, sync_status) VALUES (?, ?, ?) AS nova
		 ON DUPLICATE KEY UPDATE sync_status = nova.sync_status`,
		p.FonteID, p.EspacoID, string(p.SyncStatus)); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// obterSincronizacao devolve todas as ligações fonte-espaço.
func obterSincronizacao(ctx context.Context, tx *sql.Tx, _ json.RawMessage) (any, error) {
	linhas, err := tx.QueryContext(ctx,
		`SELECT fonte_id, espaco_id, ultimo_evento_em, sync_status FROM estado_virtual.sincronizacao_fonte ORDER BY fonte_id, espaco_id`)
	if err != nil {
		return nil, err
	}
	defer linhas.Close()
	out := []acessobd.Sincronizacao{}
	for linhas.Next() {
		var s acessobd.Sincronizacao
		var em sql.NullTime
		if err := linhas.Scan(&s.FonteID, &s.EspacoID, &em, &s.SyncStatus); err != nil {
			return nil, err
		}
		if em.Valid {
			t := em.Time
			s.UltimoEventoEm = &t
		}
		out = append(out, s)
	}
	return out, linhas.Err()
}

// limparProjecao apaga o estado virtual (para reconstruir a partir do tópico). Só com a confirmação exata.
// O C2 reconstrói a partir de eventos-validados depois disto.
func limparProjecao(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error) {
	var p acessobd.LimparProjecaoParams
	if err := lerParams(params, &p); err != nil {
		return nil, err
	}
	if p.Confirmacao != "APAGAR" {
		return nil, ErrValidacao
	}
	var total int64
	for _, tabela := range []string{"estado_virtual.estado_espaco", "estado_virtual.sincronizacao_fonte", "estado_virtual.evento_processado"} {
		r, err := tx.ExecContext(ctx, "DELETE FROM "+tabela)
		if err != nil {
			return nil, err
		}
		n, _ := r.RowsAffected()
		total += n
	}
	if _, err := tx.ExecContext(ctx, `UPDATE estado_virtual.ocupacao_parque SET ocupados = 0`); err != nil {
		return nil, err
	}
	return acessobd.LimpezaResultado{Apagados: total}, nil
}
