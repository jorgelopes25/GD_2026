package main

import (
	"fmt"
	"io"
	"log/slog"
	"sort"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
)

// sinalizacao faz no c9Falso as operações do outbox (com c.mu trancado), como o C9.
func (c *c9Falso) sinalizacao(operacao string, params, resultado any) error {
	if c.comandos == nil {
		c.comandos = map[string]*acessobd.ComandoSinalizacao{}
	}
	maxVersao := func(atuador string) int64 {
		var v int64
		for _, x := range c.comandos {
			if x.AtuadorID == atuador && x.Versao > v {
				v = x.Versao
			}
		}
		return v
	}
	copia := func(x *acessobd.ComandoSinalizacao) acessobd.ComandoSinalizacao {
		r := *x
		r.MaisRecente = x.Versao == maxVersao(x.AtuadorID)
		return r
	}
	lista := func(filtro func(*acessobd.ComandoSinalizacao) bool) []acessobd.ComandoSinalizacao {
		out := []acessobd.ComandoSinalizacao{}
		for _, x := range c.comandos {
			if filtro(x) {
				out = append(out, copia(x))
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].AtuadorID != out[j].AtuadorID {
				return out[i].AtuadorID < out[j].AtuadorID
			}
			return out[i].Versao < out[j].Versao
		})
		return out
	}
	switch operacao {
	case "alocacao.gravar_comando_sinalizacao":
		p := params.(acessobd.GravarComandoSinalizacaoParams)
		v := maxVersao(p.AtuadorID) + 1
		x := &acessobd.ComandoSinalizacao{ComandoID: fmt.Sprintf("%s-%d", p.AtuadorID, v), AtuadorID: p.AtuadorID,
			EstadoDesejado: p.EstadoDesejado, Versao: v, CausaTipo: p.CausaTipo, CausaRef: p.CausaRef, EmitidoEm: p.EmitidoEm,
			ValidadeS: p.ValidadeS, Estado: mensagens.ComandoPendente}
		if p.CausaRef != nil && (p.EstadoDesejado == mensagens.SinalAtribuido || p.EstadoDesejado == mensagens.SinalAlerta) {
			x.Texto = c.porID[*p.CausaRef].ServicoID
		}
		c.comandos[x.ComandoID] = x
		return devolver(resultado, copia(x))
	case "alocacao.marcar_comando_publicado":
		p := params.(acessobd.MarcarComandoPublicadoParams)
		x, ok := c.comandos[p.ComandoID]
		if !ok {
			return acessobd.ErrNaoEncontrado
		}
		t := p.Agora
		x.PublicadoEm = &t
	case "alocacao.marcar_comando_expirado":
		p := params.(acessobd.MarcarComandoExpiradoParams)
		x, ok := c.comandos[p.ComandoID]
		if !ok {
			return acessobd.ErrNaoEncontrado
		}
		if x.Estado != mensagens.ComandoPendente {
			return acessobd.ErrConflito
		}
		x.Estado = mensagens.ComandoExpirado
	case "alocacao.listar_comandos_pendentes":
		agora := params.(acessobd.ListarComandosPendentesParams).Agora
		return devolver(resultado, lista(func(x *acessobd.ComandoSinalizacao) bool {
			return x.Estado == mensagens.ComandoPendente &&
				(x.PublicadoEm == nil || x.PublicadoEm.Add(time.Duration(x.ValidadeS)*time.Second).Before(agora))
		}))
	case "alocacao.listar_ultimos_comandos":
		return devolver(resultado, lista(func(x *acessobd.ComandoSinalizacao) bool { return x.Versao == maxVersao(x.AtuadorID) }))
	case "alocacao.atualizar_comando":
		p := params.(acessobd.AtualizarComandoParams)
		x, ok := c.comandos[p.ComandoID]
		if !ok {
			return devolver(resultado, acessobd.ComandoAtualizado{})
		}
		if x.Versao != p.Versao || x.Versao != maxVersao(x.AtuadorID) || x.Estado != mensagens.ComandoPendente {
			r := copia(x)
			return devolver(resultado, acessobd.ComandoAtualizado{Comando: &r})
		}
		expira := x.EmitidoEm.Add(time.Duration(x.ValidadeS) * time.Second)
		if p.Resultado == mensagens.ComandoFalhado && p.ConfirmadoEm.Before(expira) && x.Tentativas+1 < p.MaxTentativas {
			x.Tentativas++
			x.PublicadoEm = nil
			r := copia(x)
			return devolver(resultado, acessobd.ComandoAtualizado{Aplicada: true, Reenviar: true, Comando: &r})
		}
		x.Estado = p.Resultado
		r := copia(x)
		return devolver(resultado, acessobd.ComandoAtualizado{Aplicada: true, Comando: &r})
	}
	return nil
}

// atuadores acrescenta à memória um painel por cais (SINAL-CAISnn), como a topologia de referência.
func atuadores(t *testing.T, mem *Memoria, cais ...string) {
	t.Helper()
	for _, e := range cais {
		dados := fmt.Appendf(nil, `{"atuador_id":"SINAL-%s","tipo":"SINALIZACAO","espaco_id":%q,"ativo":true}`, e, e)
		if err := mem.AplicarConfiguracao(envelope(t, mensagens.TipoElementoConfiguracao, mensagens.ElementoConfiguracao{
			Tipo: mensagens.ElementoAtuador, ID: "SINAL-" + e, Versao: 1, Dados: dados})); err != nil {
			t.Fatal(err)
		}
	}
}

// ultimoComando devolve o último comando publicado para um painel.
func (p *produtorFalso) ultimoComando(atuador string) (mensagens.ComandoAtuacao, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var u mensagens.ComandoAtuacao
	n := 0
	for _, c := range p.comandos {
		if c.AtuadorID == atuador {
			u = c
			n++
		}
	}
	return u, n
}

func confirmacao(t *testing.T, c mensagens.ComandoAtuacao, resultado mensagens.EstadoComando, quando time.Time) mensagens.Envelope {
	t.Helper()
	lido := c.EstadoDesejado
	return envelope(t, mensagens.TipoConfirmacaoAtuacao, mensagens.ConfirmacaoAtuacao{ComandoID: c.ComandoID, AtuadorID: c.AtuadorID,
		Versao: c.Versao, Resultado: resultado, EstadoLido: &lido, LatenciaMs: 15, ConfirmadoEm: quando})
}

func TestSinalEstadoDesejado(t *testing.T) {
	r := &alocacao.Reserva{AtribuicaoID: "A1", ServicoID: "S011", EspacoID: "CAIS03"}
	casos := []struct {
		nome     string
		ocupado  bool
		ativa    *alocacao.Reserva
		conflito bool
		estado   mensagens.EstadoSinalizacao
		texto    string
	}{
		{"livre", false, nil, false, mensagens.SinalLivre, ""},
		{"atribuído", false, r, false, mensagens.SinalAtribuido, "S011"},
		{"ocupado ganha à atribuição", true, r, false, mensagens.SinalOcupado, ""},
		{"ocupado", true, nil, false, mensagens.SinalOcupado, ""},
		{"conflito ganha a tudo", true, r, true, mensagens.SinalAlerta, "S011"},
		{"conflito sem atribuição", true, nil, true, mensagens.SinalAlerta, ""},
	}
	for _, c := range casos {
		estado, texto := EstadoDesejado(c.ocupado, c.ativa, c.conflito)
		if estado != c.estado || texto != c.texto {
			t.Errorf("%s: (%s, %q), queria (%s, %q)", c.nome, estado, texto, c.estado, c.texto)
		}
	}
}

// sinalTeste monta o cenário demo com painéis nos cais 01 a 05 e a sinalização ligada.
func sinalTeste(t *testing.T) (*Alocador, *c9Falso, *produtorFalso, *Memoria) {
	t.Helper()
	mem, _ := cenarioDemo(t)
	atuadores(t, mem, "CAIS01", "CAIS02", "CAIS03", "CAIS04", "CAIS05")
	a, c9, pub, rel := alocadorTeste(mem, 10*time.Minute)
	a.horizonteConflito = 2 * time.Minute
	a.sinal = NovaSinalizacao(c9, pub, rel, slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo(), time.Minute)
	return a, c9, pub, mem
}

// Demo: CAIS03 ATRIBUIDO S010 → OCUPADO → ALERTA S011 no conflito; depois de confirmar, CAIS04 ATRIBUIDO S011 e
// CAIS03 OCUPADO. Só se emite quando o estado muda.
func TestSinalDemo(t *testing.T) {
	a, _, pub, _ := sinalTeste(t)
	rel := a.rel.(interface{ Avancar(time.Duration) })
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	quer := map[string]string{"SINAL-CAIS01": "ATRIBUIDO S020", "SINAL-CAIS02": "ATRIBUIDO S021", "SINAL-CAIS03": "ATRIBUIDO S010",
		"SINAL-CAIS04": "LIVRE ", "SINAL-CAIS05": "OCUPADO "}
	for at, q := range quer {
		if c, n := pub.ultimoComando(at); n != 1 || string(c.EstadoDesejado)+" "+c.Texto != q || c.Versao != 1 || c.ValidadeS != 60 {
			t.Errorf("%s: %+v (%d comandos), queria %s", at, c, n, q)
		}
	}
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if len(pub.comandos) != 5 {
		t.Fatalf("o segundo ciclo sem mudanças emitiu %d comandos", len(pub.comandos)-5)
	}
	rel.Avancar(time.Minute)
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoOcupado, a.rel.Agora()); err != nil {
		t.Fatal(err)
	}
	if c, _ := pub.ultimoComando("SINAL-CAIS03"); c.EstadoDesejado != mensagens.SinalOcupado || c.Versao != 2 {
		t.Fatalf("CAIS03 depois da chegada: %+v", c)
	}
	rel.Avancar(6 * time.Minute) // 7 min: conflito
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if c, _ := pub.ultimoComando("SINAL-CAIS03"); c.EstadoDesejado != mensagens.SinalAlerta || c.Texto != "S011" {
		t.Fatalf("CAIS03 no conflito: %+v", c)
	}
	prop := atribuicaoDe(t, a, "S011", mensagens.AtribuicaoProposta)
	if c, _ := pub.ultimoComando("SINAL-CAIS04"); c.EstadoDesejado != mensagens.SinalLivre {
		t.Fatalf("a proposta não muda o painel do CAIS04: %+v", c)
	}
	if r := a.confirmarRealocacao(ctxT, comando(t, "alocacao.confirmar_realocacao", "gestor", map[string]string{"atribuicao_id": prop.AtribuicaoID})); !r.Sucesso {
		t.Fatalf("confirmar: %+v", r)
	}
	if c, _ := pub.ultimoComando("SINAL-CAIS04"); c.EstadoDesejado != mensagens.SinalAtribuido || c.Texto != "S011" {
		t.Fatalf("CAIS04 depois de confirmar: %+v", c)
	}
	if c, _ := pub.ultimoComando("SINAL-CAIS03"); c.EstadoDesejado != mensagens.SinalOcupado {
		t.Fatalf("CAIS03 depois de confirmar: %+v", c)
	}
}

// O C4 cai entre gravar e publicar (falha no produtor): no arranque seguinte o comando é republicado, sem nova
// versão.
func TestSinalRepublicaNoArranque(t *testing.T) {
	a, c9, pub, _ := sinalTeste(t)
	pub.falharComandos = fmt.Errorf("kafka em baixo")
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if len(pub.comandos) != 0 || len(c9.comandos) != 5 {
		t.Fatalf("publicados %d, gravados %d", len(pub.comandos), len(c9.comandos))
	}
	pub.falharComandos = nil
	// "Arranque" de um C4 novo com o mesmo C9.
	novo := NovaSinalizacao(c9, pub, a.rel, slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo(), time.Minute)
	if err := novo.Arrancar(ctxT); err != nil {
		t.Fatal(err)
	}
	if len(pub.comandos) != 5 {
		t.Fatalf("republicados %d, queria 5", len(pub.comandos))
	}
	for _, c := range pub.comandos {
		if c.Versao != 1 || c9.comandos[c.ComandoID].PublicadoEm == nil {
			t.Fatalf("republicado: %+v", c)
		}
	}
	// O arranque leu os últimos pedidos: o ciclo seguinte não reemite nada.
	a.sinal = novo
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if len(pub.comandos) != 5 {
		t.Fatalf("o arranque reemitiu %d comandos", len(pub.comandos)-5)
	}
}

// Confirmações: a de uma versão antiga é ignorada; FALHADO dentro da validade é reenviado até 3 envios; um
// comando sem confirmação é republicado e, fora da validade, expira e o estado volta a ser pedido.
func TestSinalConfirmacoes(t *testing.T) {
	a, c9, pub, _ := sinalTeste(t)
	rel := a.rel.(interface{ Avancar(time.Duration) })
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	v1, _ := pub.ultimoComando("SINAL-CAIS03")
	rel.Avancar(time.Minute)
	if err := mudarEspaco(t, a, "CAIS03", mensagens.EspacoOcupado, a.rel.Agora()); err != nil {
		t.Fatal(err)
	}
	v2, _ := pub.ultimoComando("SINAL-CAIS03")
	if err := a.sinal.TratarConfirmacao(ctxT, confirmacao(t, v1, mensagens.ComandoConfirmado, a.rel.Agora())); err != nil {
		t.Fatal(err)
	}
	if c9.comandos[v1.ComandoID].Estado != mensagens.ComandoPendente {
		t.Fatalf("a confirmação da versão antiga foi aplicada: %s", c9.comandos[v1.ComandoID].Estado)
	}
	// FALHADO: dois reenvios e depois fica FALHADO.
	for i := 1; i <= 3; i++ {
		if err := a.sinal.TratarConfirmacao(ctxT, confirmacao(t, v2, mensagens.ComandoFalhado, a.rel.Agora())); err != nil {
			t.Fatal(err)
		}
	}
	if _, n := pub.ultimoComando("SINAL-CAIS03"); n != 4 { // v1, v2 e dois reenvios de v2
		t.Fatalf("comandos para o CAIS03: %d, queria 4", n)
	}
	if c9.comandos[v2.ComandoID].Estado != mensagens.ComandoFalhado || c9.comandos[v2.ComandoID].Tentativas != 2 {
		t.Fatalf("v2: %+v", c9.comandos[v2.ComandoID])
	}

	// CAIS01 sem confirmação, emitido há 90 s: fora da validade, expira.
	c1, _ := pub.ultimoComando("SINAL-CAIS01")
	rel.Avancar(30 * time.Second) // 1m30 desde a emissão: fora da validade de 60 s
	if err := a.sinal.Republicar(ctxT); err != nil {
		t.Fatal(err)
	}
	if c9.comandos[c1.ComandoID].Estado != mensagens.ComandoExpirado {
		t.Fatalf("CAIS01 v1: %s", c9.comandos[c1.ComandoID].Estado)
	}
	if c9.comandos[v1.ComandoID].Estado != mensagens.ComandoExpirado {
		t.Fatalf("CAIS03 v1 (antiga, fora da validade): %s", c9.comandos[v1.ComandoID].Estado)
	}
	if err := a.Ciclo(ctxT); err != nil {
		t.Fatal(err)
	}
	if c, _ := pub.ultimoComando("SINAL-CAIS01"); c.Versao != 2 || c.EstadoDesejado != c1.EstadoDesejado {
		t.Fatalf("o estado do CAIS01 devia ser pedido de novo: %+v", c)
	}
}
