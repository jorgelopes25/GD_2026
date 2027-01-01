package gestor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func logSilencioso() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func cmd(nome string) mensagens.ComandoGestor {
	return mensagens.ComandoGestor{Comando: nome, Utilizador: "gestor-1", Parametros: json.RawMessage(`{}`)}
}

func TestDespacharIgnoraComandosDeOutroPrefixo(t *testing.T) {
	_, responder := despachar(context.Background(), []string{"topologia."}, map[string]TratadorComando{}, cmd("alocacao.x"), logSilencioso())
	if responder {
		t.Fatal("um comando de outro prefixo não tem resposta deste serviço")
	}
}

func TestDespacharComandoSemTratadorEInvalido(t *testing.T) {
	r, responder := despachar(context.Background(), []string{"topologia."}, map[string]TratadorComando{}, cmd("topologia.inexistente"), logSilencioso())
	if !responder || r.Sucesso || r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("resposta = %+v (responder %v); esperado INVALIDO", r, responder)
	}
}

func TestDespacharUsaOTratadorECompoe(t *testing.T) {
	tratadores := map[string]TratadorComando{
		"topologia.ola": func(_ context.Context, c mensagens.ComandoGestor) mensagens.RespostaGestor {
			return Ok(map[string]string{"quem": c.Utilizador})
		},
	}
	r, responder := despachar(context.Background(), []string{"topologia."}, tratadores, cmd("topologia.ola"), logSilencioso())
	if !responder || !r.Sucesso || r.Codigo != mensagens.CodigoOK {
		t.Fatalf("resposta = %+v", r)
	}
	var dados map[string]string
	json.Unmarshal(r.Dados, &dados)
	if dados["quem"] != "gestor-1" {
		t.Fatalf("dados = %v", dados)
	}
}

func TestDespacharPanicoViraErroInterno(t *testing.T) {
	tratadores := map[string]TratadorComando{
		"topologia.rebenta": func(context.Context, mensagens.ComandoGestor) mensagens.RespostaGestor {
			panic("boom")
		},
	}
	r, responder := despachar(context.Background(), []string{"topologia."}, tratadores, cmd("topologia.rebenta"), logSilencioso())
	if !responder || r.Sucesso || r.Codigo != mensagens.CodigoErroInterno {
		t.Fatalf("resposta = %+v; esperado ERRO_INTERNO", r)
	}
}

func TestDespacharComandoInvalidoNaoChegaAoTratador(t *testing.T) {
	chamado := false
	tratadores := map[string]TratadorComando{
		"topologia.x": func(context.Context, mensagens.ComandoGestor) mensagens.RespostaGestor {
			chamado = true
			return Ok(nil)
		},
	}
	sem := mensagens.ComandoGestor{Comando: "topologia.x", Utilizador: ""}
	r, _ := despachar(context.Background(), []string{"topologia."}, tratadores, sem, logSilencioso())
	if chamado || r.Codigo != mensagens.CodigoInvalido {
		t.Fatal("um comando sem utilizador não pode chegar ao tratador")
	}
}

func TestOkEErroPreenchemOsCampos(t *testing.T) {
	ok := Ok(map[string]int{"n": 1})
	if !ok.Sucesso || ok.Codigo != mensagens.CodigoOK || string(ok.Dados) != `{"n":1}` {
		t.Fatalf("Ok = %+v", ok)
	}
	e := Erro(mensagens.CodigoConflito, "versão antiga")
	if e.Sucesso || e.Codigo != mensagens.CodigoConflito || e.Erro != "versão antiga" {
		t.Fatalf("Erro = %+v", e)
	}
	_ = errors.New // as funções auxiliares não devolvem erro Go
}

func TestDespacharComVariosPrefixos(t *testing.T) {
	tratadores := map[string]TratadorComando{
		"regras.listar": func(context.Context, mensagens.ComandoGestor) mensagens.RespostaGestor { return Ok(nil) },
	}
	prefixos := []string{"indicadores.", "regras.", "alertas."}
	if r, responder := despachar(context.Background(), prefixos, tratadores, cmd("regras.listar"), logSilencioso()); !responder || !r.Sucesso {
		t.Errorf("regras.listar: responder %v, %+v", responder, r)
	}
	if _, responder := despachar(context.Background(), prefixos, tratadores, cmd("alocacao.confirmar"), logSilencioso()); responder {
		t.Error("um comando de outro serviço não tem resposta")
	}
}
