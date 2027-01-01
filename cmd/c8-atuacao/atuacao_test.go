package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var t0 = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

type pubFalso struct {
	mu     sync.Mutex
	feitas []mensagens.ConfirmacaoAtuacao
}

func (p *pubFalso) Publicar(_ context.Context, topico, chave, tipo string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := payload.(mensagens.ConfirmacaoAtuacao)
	if topico != mensagens.TopicoConfirmacoesAtuacao || tipo != mensagens.TipoConfirmacaoAtuacao || chave != c.AtuadorID {
		return mensagens.Envelope{}, fmt.Errorf("publicação inesperada %s %s %s", topico, tipo, chave)
	}
	if err := c.Validar(); err != nil {
		return mensagens.Envelope{}, err
	}
	p.feitas = append(p.feitas, c)
	return mensagens.Envelope{}, nil
}

func (p *pubFalso) ultima() mensagens.ConfirmacaoAtuacao {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.feitas[len(p.feitas)-1]
}

type gwFalso struct {
	enviados []mensagens.ComandoAtuacao
	falhar   error
}

func (g *gwFalso) Enviar(_ context.Context, c mensagens.ComandoAtuacao) (mensagens.EstadoSinalizacao, time.Duration, error) {
	g.enviados = append(g.enviados, c)
	if g.falhar != nil {
		return "", 50 * time.Millisecond, g.falhar
	}
	return c.EstadoDesejado, 20 * time.Millisecond, nil
}

func env(t *testing.T, tipo string, payload any) mensagens.Envelope {
	t.Helper()
	e, err := mensagens.NovoEnvelope(tipo, "teste", "t", payload, t0)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func atuacaoTeste(t *testing.T) (*Atuacao, *pubFalso, *gwFalso, *relogio.Falso) {
	t.Helper()
	pub, gw, rel := &pubFalso{}, &gwFalso{}, relogio.NovoFalso(t0)
	a := NovaAtuacao(pub, gw, rel, slog.New(slog.NewTextHandler(io.Discard, nil)), metricas.Novo())
	for i, d := range []string{
		`{"atuador_id":"SINAL-CAIS03","tipo":"SINALIZACAO","espaco_id":"CAIS03","ativo":true}`,
		`{"atuador_id":"SINAL-CAIS04","tipo":"SINALIZACAO","espaco_id":"CAIS04","ativo":false}`,
		`{"atuador_id":"CANCELA-N","tipo":"CANCELA","espaco_id":"ACESSO-N","ativo":true}`,
	} {
		ids := []string{"SINAL-CAIS03", "SINAL-CAIS04", "CANCELA-N"}
		err := a.AplicarConfiguracao(env(t, mensagens.TipoElementoConfiguracao, mensagens.ElementoConfiguracao{
			Tipo: mensagens.ElementoAtuador, ID: ids[i], Versao: 1, Dados: []byte(d)}))
		if (err != nil) != (ids[i] == "CANCELA-N") {
			t.Fatalf("%s: %v", ids[i], err)
		}
	}
	return a, pub, gw, rel
}

func cmd(atuador string, versao int64, emitido time.Time) mensagens.ComandoAtuacao {
	return mensagens.ComandoAtuacao{ComandoID: fmt.Sprintf("%s-%d", atuador, versao), AtuadorID: atuador, EstadoDesejado: mensagens.SinalAlerta,
		Texto: "S011", Versao: versao, EmitidoEm: emitido, ValidadeS: 60}
}

func TestComandoRecusadoNaoEnvia(t *testing.T) {
	a, pub, gw, _ := atuacaoTeste(t)
	for _, at := range []string{"CANCELA-N", "SINAL-CAIS04", "SINAL-INVENTADO"} {
		if err := a.TratarComando(context.Background(), env(t, mensagens.TipoComandoAtuacao, cmd(at, 1, t0))); err != nil {
			t.Fatal(err)
		}
		if c := pub.ultima(); c.Resultado != mensagens.ComandoRecusado || c.AtuadorID != at || c.Erro == "" {
			t.Fatalf("%s: %+v", at, c)
		}
	}
	if len(gw.enviados) != 0 {
		t.Fatalf("enviou %d comandos recusados", len(gw.enviados))
	}
}

func TestComandoVersoesEValidade(t *testing.T) {
	a, pub, gw, rel := atuacaoTeste(t)
	ctx := context.Background()
	tratar := func(c mensagens.ComandoAtuacao) {
		t.Helper()
		if err := a.TratarComando(ctx, env(t, mensagens.TipoComandoAtuacao, c)); err != nil {
			t.Fatal(err)
		}
	}
	tratar(cmd("SINAL-CAIS03", 5, t0))
	if c := pub.ultima(); c.Resultado != mensagens.ComandoConfirmado || *c.EstadoLido != mensagens.SinalAlerta || c.LatenciaMs != 20 || c.Versao != 5 {
		t.Fatalf("confirmação: %+v", c)
	}
	tratar(cmd("SINAL-CAIS03", 4, t0)) // antiga: ignorada
	if len(pub.feitas) != 1 || len(gw.enviados) != 1 {
		t.Fatalf("versão antiga: %d confirmações, %d envios", len(pub.feitas), len(gw.enviados))
	}
	tratar(cmd("SINAL-CAIS03", 5, t0)) // igual: confirmação repetida, sem reenvio
	if len(pub.feitas) != 2 || len(gw.enviados) != 1 || pub.ultima().Resultado != mensagens.ComandoConfirmado {
		t.Fatalf("versão igual: %d confirmações, %d envios", len(pub.feitas), len(gw.enviados))
	}
	rel.Avancar(2 * time.Minute)
	tratar(cmd("SINAL-CAIS03", 6, t0)) // emitido há 2 min, validade 60 s
	if c := pub.ultima(); c.Resultado != mensagens.ComandoExpirado || len(gw.enviados) != 1 {
		t.Fatalf("expirado: %+v", c)
	}
	gw.falhar = errors.New("3 tentativas: gateway respondeu 503")
	tratar(cmd("SINAL-CAIS03", 7, rel.Agora()))
	if c := pub.ultima(); c.Resultado != mensagens.ComandoFalhado || c.Erro == "" {
		t.Fatalf("falhado: %+v", c)
	}
	gw.falhar = nil
	tratar(cmd("SINAL-CAIS03", 7, rel.Agora())) // o C4 reenvia a mesma versão depois de FALHADO
	if c := pub.ultima(); c.Resultado != mensagens.ComandoConfirmado || c.Versao != 7 {
		t.Fatalf("reenvio: %+v", c)
	}
}

func TestComandoIlegivelDescartado(t *testing.T) {
	a, _, _, _ := atuacaoTeste(t)
	if err := a.TratarComando(context.Background(), env(t, mensagens.TipoComandoAtuacao, map[string]any{"x": 1})); !errors.Is(err, kafka.ErrDescartar) {
		t.Fatalf("sem ids: %v", err)
	}
}
