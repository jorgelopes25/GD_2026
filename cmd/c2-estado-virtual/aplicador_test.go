package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// c9Falso imita as operações estado.* do C9, com as mesmas regras de registar_transicao:
// evento repetido → DUPLICADO; último evento diferente do esperado → CONFLITO; parque acima da capacidade → CONFLITO.
type c9Falso struct {
	mu       sync.Mutex
	eventos  map[string]bool
	espacos  map[string]mensagens.EstadoEspacoMsg
	sinc     map[string]acessobd.Sincronizacao
	parque   mensagens.EstadoParqueMsg
	posicoes map[int32]int64
	falhar   error // devolvido uma vez pela próxima registar_transicao
}

func novoC9Falso() *c9Falso {
	return &c9Falso{eventos: map[string]bool{}, espacos: map[string]mensagens.EstadoEspacoMsg{},
		sinc: map[string]acessobd.Sincronizacao{}, posicoes: map[int32]int64{}}
}

func (c *c9Falso) Executar(_ context.Context, operacao, chave string, params, resultado any) error {
	if chave == "" {
		return fmt.Errorf("%w: %s sem chave de ordenação", acessobd.ErrInvalido, operacao)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	bruto, _ := json.Marshal(params)
	switch operacao {
	case "estado.iniciar_parque":
		var p acessobd.IniciarParqueParams
		json.Unmarshal(bruto, &p)
		c.parque.ParqueID, c.parque.Capacidade = p.ParqueID, p.Capacidade
		devolverC2(resultado, c.parque)
	case "estado.obter_parque":
		devolverC2(resultado, c.parque)
	case "estado.obter_espacos":
		lista := []mensagens.EstadoEspacoMsg{}
		for _, e := range c.espacos {
			lista = append(lista, e)
		}
		devolverC2(resultado, lista)
	case "estado.obter_sincronizacao":
		lista := []acessobd.Sincronizacao{}
		for _, s := range c.sinc {
			lista = append(lista, s)
		}
		devolverC2(resultado, lista)
	case "estado.obter_posicoes":
		devolverC2(resultado, c.posicoes)
	case "estado.registar_transicao":
		if c.falhar != nil {
			err := c.falhar
			c.falhar = nil
			return err
		}
		var p acessobd.TransicaoParams
		json.Unmarshal(bruto, &p)
		ev := p.Evento
		if c.eventos[ev.EventoID] {
			return acessobd.ErrDuplicado
		}
		if p.Aplicado && p.EstadoNovo != nil {
			atual, existe := c.espacos[ev.EspacoID]
			if existe && !mesmoID(atual.UltimoEventoID, p.UltimoEventoIDEsperado) {
				return acessobd.ErrConflito
			}
		}
		if p.Parque != nil {
			if n := c.parque.Ocupados + p.Parque.Delta; n > c.parque.Capacidade || n < 0 {
				return acessobd.ErrConflito
			}
			c.parque.Ocupados += p.Parque.Delta
		}
		if p.Aplicado && p.EstadoNovo != nil {
			id, em := ev.EventoID, ev.Timestamp
			c.espacos[ev.EspacoID] = mensagens.EstadoEspacoMsg{EspacoID: ev.EspacoID, Estado: *p.EstadoNovo, UltimoEventoID: &id, UltimoEventoEm: &em}
		}
		c.eventos[ev.EventoID] = true
		chaveSinc := ev.FonteID + "|" + ev.EspacoID
		em := ev.Timestamp
		if antes := c.sinc[chaveSinc].UltimoEventoEm; antes != nil && antes.After(em) {
			em = *antes
		}
		c.sinc[chaveSinc] = acessobd.Sincronizacao{FonteID: ev.FonteID, EspacoID: ev.EspacoID, UltimoEventoEm: &em, SyncStatus: mensagens.SincSincronizado}
		if atual, existe := c.posicoes[p.Particao]; !existe || p.Posicao > atual {
			c.posicoes[p.Particao] = p.Posicao
		}
	case "estado.atualizar_sincronizacao":
		if c.falhar != nil {
			err := c.falhar
			c.falhar = nil
			return err
		}
		var p acessobd.SincronizacaoParams
		json.Unmarshal(bruto, &p)
		linha := c.sinc[p.FonteID+"|"+p.EspacoID]
		linha.FonteID, linha.EspacoID, linha.SyncStatus = p.FonteID, p.EspacoID, p.SyncStatus
		c.sinc[p.FonteID+"|"+p.EspacoID] = linha
	case "estado.limpar_projecao":
		var p acessobd.LimparProjecaoParams
		json.Unmarshal(bruto, &p)
		if p.Confirmacao != "APAGAR" {
			return acessobd.ErrInvalido
		}
		n := len(c.espacos) + len(c.sinc) + len(c.eventos)
		c.eventos, c.espacos = map[string]bool{}, map[string]mensagens.EstadoEspacoMsg{}
		c.sinc, c.posicoes = map[string]acessobd.Sincronizacao{}, map[int32]int64{}
		c.parque.Ocupados = 0
		devolverC2(resultado, acessobd.LimpezaResultado{Apagados: int64(n)})
	default:
		return errors.New("operação inesperada no teste: " + operacao)
	}
	return nil
}

func mesmoID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func devolverC2(destino, valor any) {
	if destino == nil {
		return
	}
	b, _ := json.Marshal(valor)
	json.Unmarshal(b, destino)
}

// publicacao é uma mensagem publicada pelo C2.
type publicacao struct {
	topico, chave, tipo string
	payload             any
}

type produtorFalso struct {
	mu     sync.Mutex
	feitas []publicacao
}

func (p *produtorFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.feitas = append(p.feitas, publicacao{topico, chave, tipo, payload})
	return mensagens.Envelope{}, nil
}

// desde devolve as publicações feitas a partir do índice i.
func (p *produtorFalso) desde(i int) []publicacao {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]publicacao(nil), p.feitas[i:]...)
}

func (p *produtorFalso) total() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.feitas)
}

// topologiaTeste carrega a topologia de referência, com a capacidade do parque dada.
func topologiaTeste(t *testing.T, capacidade int) *Topologia {
	t.Helper()
	ref, err := dadosref.LerTopologia("../../dados/topologia_referencia.json")
	if err != nil {
		t.Fatal(err)
	}
	ref.Parque.CapacidadeViaturas = capacidade
	top := NovaTopologia()
	aplicar := func(tipo mensagens.TipoElemento, id string, dados any) {
		b, _ := json.Marshal(dados)
		if _, err := top.Aplicar(mensagens.ElementoConfiguracao{Tipo: tipo, ID: id, Versao: 1, Dados: b}); err != nil {
			t.Fatalf("topologia de teste: %v", err)
		}
	}
	aplicar(mensagens.ElementoParque, ref.Parque.ParqueID, ref.Parque)
	for _, e := range ref.Espacos {
		aplicar(mensagens.ElementoEspaco, e.EspacoID, e)
	}
	for _, f := range ref.Fontes {
		aplicar(mensagens.ElementoFonte, f.FonteID, f)
	}
	return top
}

type ambienteC2 struct {
	a   *Aplicador
	c9  *c9Falso
	pub *produtorFalso
	reg *metricas.Registo
	t0  time.Time
	pos int64
}

func novoAmbienteC2(t *testing.T, capacidade int) *ambienteC2 {
	t.Helper()
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	amb := &ambienteC2{c9: novoC9Falso(), pub: &produtorFalso{}, reg: metricas.Novo(), t0: t0}
	amb.a = NovoAplicador(amb.c9, amb.pub, topologiaTeste(t, capacidade), relogio.NovoFalso(t0.Add(time.Hour)),
		slog.New(slog.NewTextHandler(io.Discard, nil)), amb.reg)
	if err := amb.a.Arrancar(context.Background()); err != nil {
		t.Fatalf("arrancar: %v", err)
	}
	return amb
}

// evento aplica um evento e devolve o erro do aplicador.
func (amb *ambienteC2) evento(id, fonte, espaco string, tipo mensagens.TipoEvento, seg int) error {
	ev := mensagens.EventoValidado{
		EventoFisico: mensagens.EventoFisico{EventoID: id, FonteID: fonte, EspacoID: espaco, TipoEvento: tipo,
			Timestamp: amb.t0.Add(time.Duration(seg) * time.Second)},
		RecebidoEm: amb.t0.Add(time.Duration(seg) * time.Second), ValidadoEm: amb.t0.Add(time.Duration(seg) * time.Second),
	}
	amb.pos++
	return amb.a.Aplicar(context.Background(), ev, mensagens.TopicoEventosValidados, 0, amb.pos)
}

func estadosPublicados(pubs []publicacao, espaco string) []mensagens.EstadoEspacoMsg {
	var out []mensagens.EstadoEspacoMsg
	for _, p := range pubs {
		if p.tipo == mensagens.TipoEstadoEspaco && p.chave == espaco {
			out = append(out, p.payload.(mensagens.EstadoEspacoMsg))
		}
	}
	return out
}

func anomaliasPublicadas(pubs []publicacao) []mensagens.Anomalia {
	var out []mensagens.Anomalia
	for _, p := range pubs {
		if p.tipo == mensagens.TipoAnomalia {
			out = append(out, p.payload.(mensagens.Anomalia))
		}
	}
	return out
}

func TestAplicadorArranquePublicaTudo(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	pubs := amb.pub.desde(0)
	espacos := len(amb.a.top.Espacos())
	if len(pubs) != espacos+1 {
		t.Fatalf("arranque publicou %d mensagens; esperado %d espaços + 1 parque", len(pubs), espacos)
	}
	ultimo := pubs[len(pubs)-1]
	if ultimo.tipo != mensagens.TipoEstadoParque || ultimo.chave != "PARQUE:CCTB" {
		t.Fatalf("última publicação = %s %s; esperado o parque", ultimo.tipo, ultimo.chave)
	}
	if e := estadosPublicados(pubs, "CAIS03"); len(e) != 1 || e[0].Estado != mensagens.EspacoDesconhecido {
		t.Fatalf("CAIS03 no arranque: %+v", e)
	}
}

func TestAplicadorOcupacaoOcupacaoLibertacaoPublicaDuasAlteracoes(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	inicio := amb.pub.total()
	for i, tipo := range []mensagens.TipoEvento{mensagens.EventoOcupacao, mensagens.EventoOcupacao, mensagens.EventoLibertacao} {
		if err := amb.evento("E"+string(rune('1'+i)), "SENSOR-CAIS03", "CAIS03", tipo, i); err != nil {
			t.Fatal(err)
		}
	}
	e := estadosPublicados(amb.pub.desde(inicio), "CAIS03")
	if len(e) != 2 || e[0].Estado != mensagens.EspacoOcupado || e[1].Estado != mensagens.EspacoLivre {
		t.Fatalf("publicações de CAIS03: %+v; esperado OCUPADO e LIVRE", e)
	}
	if e[1].SyncStatus != mensagens.SincSincronizado || *e[1].UltimoEventoID != "E3" {
		t.Fatalf("última publicação: %+v", e[1])
	}
	if amb.c9.espacos["CAIS03"].Estado != mensagens.EspacoLivre || amb.c9.posicoes[0] != 3 {
		t.Fatalf("C9: CAIS03=%s posição=%d", amb.c9.espacos["CAIS03"].Estado, amb.c9.posicoes[0])
	}
	// Métricas (T37): 2 aplicados, 1 sem mudança (a 2.ª ocupação é um heartbeat), 3 idas ao C9.
	m := amb.reg.Instantaneo()
	if m["aplicados"] != int64(2) || m["sem_mudanca"] != int64(1) {
		t.Fatalf("aplicados = %v, sem_mudanca = %v; esperado 2 e 1", m["aplicados"], m["sem_mudanca"])
	}
	if r, ok := m["latencia_c9"].(map[string]any); !ok || r["n"] != 3 {
		t.Fatalf("latencia_c9 = %v; esperado n=3", m["latencia_c9"])
	}
}

func TestAplicadorEntradaComParqueCheio(t *testing.T) {
	amb := novoAmbienteC2(t, 1)
	if err := amb.evento("E1", "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada, 0); err != nil {
		t.Fatal(err)
	}
	inicio := amb.pub.total()
	if err := amb.evento("E2", "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada, 1); err != nil {
		t.Fatal(err)
	}
	pubs := amb.pub.desde(inicio)
	anom := anomaliasPublicadas(pubs)
	if len(pubs) != 1 || len(anom) != 1 || anom[0].Motivo != mensagens.MotivoCapacidadeExcedida {
		t.Fatalf("publicações depois da 2.ª entrada: %+v; esperado só a anomalia CAPACIDADE_EXCEDIDA", pubs)
	}
	if amb.c9.parque.Ocupados != 1 {
		t.Fatalf("ocupados no C9 = %d; esperado 1", amb.c9.parque.Ocupados)
	}
}

func TestAplicadorDuplicadoRepublicaSemMudar(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 0)
	inicio := amb.pub.total()
	if err := amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 0); err != nil {
		t.Fatal(err)
	}
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS03"); len(e) != 1 || e[0].Estado != mensagens.EspacoOcupado {
		t.Fatalf("republicação: %+v", e)
	}
	if n := amb.reg.Instantaneo()["duplicados_bd"]; n != int64(1) {
		t.Fatalf("duplicados_bd = %v; esperado 1", n)
	}
}

func TestAplicadorConflitoRecarregaEDecideDeNovo(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	// Outro escritor (ou uma memória atrasada) deixou o CAIS03 OCUPADO no C9 sem a memória saber.
	id, em := "EX", amb.t0
	amb.c9.espacos["CAIS03"] = mensagens.EstadoEspacoMsg{EspacoID: "CAIS03", Estado: mensagens.EspacoOcupado, UltimoEventoID: &id, UltimoEventoEm: &em}
	inicio := amb.pub.total()
	if err := amb.evento("E5", "SENSOR-CAIS03", "CAIS03", mensagens.EventoLibertacao, 5); err != nil {
		t.Fatal(err)
	}
	if amb.c9.espacos["CAIS03"].Estado != mensagens.EspacoLivre {
		t.Fatalf("C9 CAIS03 = %s; esperado LIVRE depois de recarregar", amb.c9.espacos["CAIS03"].Estado)
	}
	if e := estadosPublicados(amb.pub.desde(inicio), "CAIS03"); len(e) != 1 || e[0].Estado != mensagens.EspacoLivre {
		t.Fatalf("publicações: %+v", e)
	}
	if n := amb.reg.Instantaneo()["conflitos"]; n != int64(1) {
		t.Fatalf("conflitos = %v; esperado 1", n)
	}
}

func TestAplicadorErroDoC9DevolveErroParaRepetir(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	amb.c9.falhar = acessobd.ErrTimeout
	err := amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 0)
	if err == nil || errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("erro = %v; esperado um erro para o consumidor repetir", err)
	}
	if atual, _ := amb.a.mem.atual("CAIS03"); atual.Estado != mensagens.EspacoDesconhecido {
		t.Fatal("a memória mudou sem o C9 ter gravado")
	}
	amb.pos--
	if err := amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 0); err != nil {
		t.Fatalf("repetição: %v", err)
	}
	if amb.c9.espacos["CAIS03"].Estado != mensagens.EspacoOcupado {
		t.Fatal("a repetição não gravou")
	}
}

func TestAplicadorEspacoDesconhecidoDaAnomaliaEAvanca(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	inicio := amb.pub.total()
	if err := amb.evento("E1", "SENSOR-X", "CAIS99", mensagens.EventoOcupacao, 0); err != nil {
		t.Fatal(err)
	}
	anom := anomaliasPublicadas(amb.pub.desde(inicio))
	if len(anom) != 1 || anom[0].Motivo != mensagens.MotivoTransicaoInvalida || anom[0].Origem != "c2-estado-virtual" {
		t.Fatalf("anomalias: %+v", anom)
	}
	if _, existe := amb.c9.espacos["CAIS99"]; existe || amb.c9.posicoes[0] != 1 {
		t.Fatal("o espaço desconhecido não pode ganhar estado, mas a posição tem de avançar")
	}
}

func TestAplicadorForaDeSequenciaNaoMudaEstado(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 10)
	inicio := amb.pub.total()
	amb.evento("E2", "SENSOR-CAIS03", "CAIS03", mensagens.EventoLibertacao, 5)
	anom := anomaliasPublicadas(amb.pub.desde(inicio))
	if len(anom) != 1 || anom[0].Motivo != mensagens.MotivoForaDeSequencia {
		t.Fatalf("anomalias: %+v", anom)
	}
	if amb.c9.espacos["CAIS03"].Estado != mensagens.EspacoOcupado {
		t.Fatal("um evento atrasado mudou o estado")
	}
}

func TestAplicadorRetomaPeloC9(t *testing.T) {
	amb := novoAmbienteC2(t, 60)
	amb.evento("E1", "SENSOR-CAIS03", "CAIS03", mensagens.EventoOcupacao, 0)
	amb.evento("E2", "CANCELA-N", "ACESSO-N", mensagens.EventoEntrada, 1)

	// Novo processo: memória vazia, o mesmo C9.
	pub := &produtorFalso{}
	novo := NovoAplicador(amb.c9, pub, topologiaTeste(t, 60), relogio.NovoFalso(amb.t0.Add(2*time.Hour)),
		slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo())
	if err := novo.Arrancar(context.Background()); err != nil {
		t.Fatal(err)
	}
	pos, err := novo.Posicoes(context.Background())
	if err != nil || pos[mensagens.TopicoEventosValidados][0] != 2 {
		t.Fatalf("posições = %v (%v); esperado partição 0 na posição 2", pos, err)
	}
	if e := estadosPublicados(pub.desde(0), "CAIS03"); len(e) != 1 || e[0].Estado != mensagens.EspacoOcupado {
		t.Fatalf("CAIS03 depois de retomar: %+v", e)
	}
	if p := novo.mem.mensagemParque(amb.t0); p.Ocupados != 1 {
		t.Fatalf("ocupados depois de retomar = %d; esperado 1", p.Ocupados)
	}
}

func TestTopologiaIgnoraVersoesAntigasEAvisaMudancaDoParque(t *testing.T) {
	top := NovaTopologia()
	parque := func(versao, capacidade int) mensagens.ElementoConfiguracao {
		b, _ := json.Marshal(mensagens.Parque{ParqueID: "CCTB", Designacao: "Terminal", CapacidadeViaturas: capacidade})
		return mensagens.ElementoConfiguracao{Tipo: mensagens.ElementoParque, ID: "CCTB", Versao: versao, Dados: b}
	}
	if mudou, err := top.Aplicar(parque(2, 60)); err != nil || !mudou {
		t.Fatalf("versão 2: mudou=%v erro=%v", mudou, err)
	}
	if mudou, _ := top.Aplicar(parque(1, 10)); mudou {
		t.Fatal("uma versão antiga não pode mudar o parque")
	}
	if p, _ := top.Parque(); p.CapacidadeViaturas != 60 {
		t.Fatalf("capacidade = %d; esperado 60", p.CapacidadeViaturas)
	}
}
