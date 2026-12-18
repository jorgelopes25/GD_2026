//go:build integracao

package main

import (
	"encoding/json"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// evento monta um evento validado de teste.
func evento(id, espaco string, tipo mensagens.TipoEvento, estado mensagens.EstadoEspaco, minuto int) mensagens.EventoValidado {
	return mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{EventoID: id, FonteID: "T17-SENSOR-" + espaco, EspacoID: espaco,
			TipoEvento: tipo, Estado: estado, Timestamp: instante.Add(timeMinuto(minuto))},
		RecebidoEm: instante.Add(timeMinuto(minuto)),
		ValidadoEm: instante.Add(timeMinuto(minuto)),
	}
}

func ptr[T any](v T) *T { return &v }

func TestRegistarTransicaoDuplicadoNaoMudaOEstado(t *testing.T) {
	e, db := prepararT17(t)
	espaco := prefixoT17 + "CAIS"
	ev1 := evento(prefixoT17+"E1", espaco, mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1)
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: ev1, Topico: prefixoT17 + "eventos", Particao: 0, Posicao: 1, Aplicado: true,
		EstadoNovo: ptr(mensagens.EspacoOcupado)}))

	// Outra transição, aplicada: o espaço passa a LIVRE.
	ev2 := evento(prefixoT17+"E2", espaco, mensagens.EventoLibertacao, mensagens.EspacoLivre, 2)
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: ev2, Topico: prefixoT17 + "eventos", Particao: 0, Posicao: 2, Aplicado: true,
		EstadoNovo: ptr(mensagens.EspacoLivre), UltimoEventoIDEsperado: ptr(ev1.EventoID)}))

	// O mesmo E1 outra vez: DUPLICADO, e o estado continua LIVRE (não voltou a OCUPADO).
	esperarCodigo(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: ev1, Topico: prefixoT17 + "eventos", Particao: 0, Posicao: 1, Aplicado: true,
		EstadoNovo: ptr(mensagens.EspacoOcupado)}), mensagens.CodigoDuplicado)

	var estado string
	db.QueryRow(`SELECT estado_atual FROM estado_virtual.estado_espaco WHERE espaco_id = ?`, espaco).Scan(&estado)
	if estado != string(mensagens.EspacoLivre) {
		t.Fatalf("estado = %s; esperado LIVRE (o duplicado não pode mudar o estado)", estado)
	}
}

func TestRegistarTransicaoComUltimoEventoErradoEConflito(t *testing.T) {
	e, _ := prepararT17(t)
	espaco := prefixoT17 + "CAIS-C"
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: evento(prefixoT17+"C1", espaco, mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1), Topico: "t", Aplicado: true,
		EstadoNovo: ptr(mensagens.EspacoOcupado)}))
	// Esperava-se outro último evento: o estado não pode ser alterado às cegas.
	esperarCodigo(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: evento(prefixoT17+"C2", espaco, mensagens.EventoLibertacao, mensagens.EspacoLivre, 2), Topico: "t", Aplicado: true,
		EstadoNovo: ptr(mensagens.EspacoLivre), UltimoEventoIDEsperado: ptr("OUTRO")}), mensagens.CodigoConflito)
}

func TestRegistarTransicaoParqueNoLimiteFazRollbackDoEvento(t *testing.T) {
	e, db := prepararT17(t)
	parque := prefixoT17 + "PARQUE"
	esperarSucesso(t, chamar(t, e, "estado.iniciar_parque", acessobd.IniciarParqueParams{ParqueID: parque, Capacidade: 1}))
	ok := evento(prefixoT17+"P1", prefixoT17+"CAIS-P", mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1)
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: ok, Topico: "t", Aplicado: true, EstadoNovo: ptr(mensagens.EspacoOcupado),
		Parque: &acessobd.DeltaParque{ParqueID: parque, Delta: 1}}))

	// Segunda entrada com capacidade esgotada: CONFLITO, e o evento também não pode ficar gravado.
	cheio := evento(prefixoT17+"P2", prefixoT17+"CAIS-P", mensagens.EventoOcupacao, mensagens.EspacoOcupado, 2)
	esperarCodigo(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: cheio, Topico: "t", Aplicado: true, EstadoNovo: ptr(mensagens.EspacoOcupado),
		UltimoEventoIDEsperado: ptr(ok.EventoID), Parque: &acessobd.DeltaParque{ParqueID: parque, Delta: 1}}), mensagens.CodigoConflito)
	if n := contarLinhas(t, db, `SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id = ?`, cheio.EventoID); n != 0 {
		t.Fatal("o evento que excedeu a capacidade ficou gravado: o ROLLBACK não aconteceu")
	}
}

func TestObterParqueNaoEncontradoEIniciarMantemOcupacao(t *testing.T) {
	e, _ := prepararT17(t)
	esperarCodigo(t, chamar(t, e, "estado.obter_parque", acessobd.ParqueParams{ParqueID: prefixoT17 + "NAO"}), mensagens.CodigoNaoEncontrado)

	parque := prefixoT17 + "PQ"
	esperarSucesso(t, chamar(t, e, "estado.iniciar_parque", acessobd.IniciarParqueParams{ParqueID: parque, Capacidade: 5}))
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: evento(prefixoT17+"Q1", prefixoT17+"CAIS-Q", mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1), Topico: "t",
		Aplicado: true, EstadoNovo: ptr(mensagens.EspacoOcupado), Parque: &acessobd.DeltaParque{ParqueID: parque, Delta: 2}}))
	// Mudar a capacidade não pode apagar as ocupações atuais.
	r := esperarSucesso(t, chamar(t, e, "estado.iniciar_parque", acessobd.IniciarParqueParams{ParqueID: parque, Capacidade: 9}))
	var p mensagens.EstadoParqueMsg
	json.Unmarshal(r.Dados, &p)
	if p.Ocupados != 2 || p.Capacidade != 9 {
		t.Fatalf("parque = ocupados %d capacidade %d; esperado 2 e 9", p.Ocupados, p.Capacidade)
	}
}

func TestObterEspacosDevolveOPiorSincronismo(t *testing.T) {
	e, _ := prepararT17(t)
	espaco := prefixoT17 + "CAIS-S"
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: evento(prefixoT17+"S1", espaco, mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1), Topico: "t",
		Aplicado: true, EstadoNovo: ptr(mensagens.EspacoOcupado)}))
	esperarSucesso(t, chamar(t, e, "estado.atualizar_sincronizacao", acessobd.SincronizacaoParams{
		FonteID: prefixoT17 + "SENSOR-OUTRA", EspacoID: espaco, SyncStatus: mensagens.SincDesatualizado}))

	r := esperarSucesso(t, chamar(t, e, "estado.obter_espacos", map[string]any{}))
	var espacos []mensagens.EstadoEspacoMsg
	json.Unmarshal(r.Dados, &espacos)
	for _, m := range espacos {
		if m.EspacoID == espaco {
			if m.SyncStatus != mensagens.SincDesatualizado || m.Estado != mensagens.EspacoOcupado {
				t.Fatalf("espaço = %+v; esperado OCUPADO e DESATUALIZADO (o pior dos dois)", m)
			}
			return
		}
	}
	t.Fatal("o espaço de teste não aparece em estado.obter_espacos")
}

func TestAtualizarSincronizacaoRejeitaEstadoDesconhecido(t *testing.T) {
	e, _ := prepararT17(t)
	esperarCodigo(t, chamar(t, e, "estado.atualizar_sincronizacao", acessobd.SincronizacaoParams{
		FonteID: prefixoT17 + "F", EspacoID: prefixoT17 + "E", SyncStatus: "TALVEZ"}), mensagens.CodigoInvalido)
	esperarSucesso(t, chamar(t, e, "estado.atualizar_sincronizacao", acessobd.SincronizacaoParams{
		FonteID: prefixoT17 + "F", EspacoID: prefixoT17 + "E", SyncStatus: mensagens.SincSincronizado}))
	r := esperarSucesso(t, chamar(t, e, "estado.obter_sincronizacao", map[string]any{}))
	if len(r.Dados) == 0 {
		t.Fatal("a lista de sincronização veio vazia")
	}
}

func TestObterPosicoesDaPorTopico(t *testing.T) {
	e, _ := prepararT17(t)
	topico := prefixoT17 + "topico"
	esperarSucesso(t, chamar(t, e, "estado.registar_transicao", acessobd.TransicaoParams{
		Evento: evento(prefixoT17+"POS1", prefixoT17+"CAIS-POS", mensagens.EventoOcupacao, mensagens.EspacoOcupado, 1),
		Topico: topico, Particao: 1, Posicao: 42}))
	r := esperarSucesso(t, chamar(t, e, "estado.obter_posicoes", acessobd.TopicoParams{Topico: topico}))
	var pos map[string]int64
	json.Unmarshal(r.Dados, &pos)
	if pos["1"] != 42 {
		t.Fatalf("posições = %v; esperado {1: 42}", pos)
	}
}

func TestLimparProjecaoSemConfirmacaoFalha(t *testing.T) {
	// O caminho de sucesso apaga o estado virtual inteiro: não se corre contra dados de desenvolvimento.
	e, _ := prepararT17(t)
	esperarCodigo(t, chamar(t, e, "estado.limpar_projecao", acessobd.LimparProjecaoParams{Confirmacao: "sim"}), mensagens.CodigoInvalido)
}
