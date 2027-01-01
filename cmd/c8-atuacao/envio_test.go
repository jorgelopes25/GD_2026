package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

var comandoTeste = mensagens.ComandoAtuacao{ComandoID: "SINAL-CAIS03-7", AtuadorID: "SINAL-CAIS03", EstadoDesejado: mensagens.SinalAlerta,
	Texto: "S011", Versao: 7, EmitidoEm: time.Now(), ValidadeS: 60}

// gatewayTeste responde com as respostas dadas, por ordem (a última repete-se); "lento" não responde a tempo.
func gatewayTeste(t *testing.T, respostas ...string) (*Enviador, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(n.Add(1)) - 1
		if r.Method != http.MethodPost || r.URL.Path != "/paineis/SINAL-CAIS03" {
			t.Errorf("pedido inesperado: %s %s", r.Method, r.URL.Path)
		}
		var c corpoPainel
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil || c.Versao != 7 || c.Texto != "S011" {
			t.Errorf("corpo: %+v (%v)", c, err)
		}
		switch respostas[min(i, len(respostas)-1)] {
		case "lento":
			<-r.Context().Done()
		case "503":
			http.Error(w, "x", http.StatusServiceUnavailable)
		default:
			w.Write([]byte(`{"estado_lido":"ALERTA"}`))
		}
	}))
	t.Cleanup(srv.Close)
	e, err := NovoEnviador(srv.URL+"/", relogio.Real())
	if err != nil {
		t.Fatal(err)
	}
	e.timeout, e.espera = 100*time.Millisecond, 10*time.Millisecond
	return e, &n
}

func TestEnvioSucesso(t *testing.T) {
	e, n := gatewayTeste(t, "ok")
	lido, _, err := e.Enviar(context.Background(), comandoTeste)
	if err != nil || lido != mensagens.SinalAlerta || n.Load() != 1 {
		t.Fatalf("lido %q, erro %v, pedidos %d", lido, err, n.Load())
	}
}

func TestEnvio503TentaDeNovo(t *testing.T) {
	e, n := gatewayTeste(t, "503", "ok")
	if lido, _, err := e.Enviar(context.Background(), comandoTeste); err != nil || lido != mensagens.SinalAlerta || n.Load() != 2 {
		t.Fatalf("lido %q, erro %v, pedidos %d", lido, err, n.Load())
	}
	e, n = gatewayTeste(t, "503")
	if _, _, err := e.Enviar(context.Background(), comandoTeste); err == nil || n.Load() != 3 {
		t.Fatalf("sempre 503: erro %v, pedidos %d", err, n.Load())
	}
}

func TestEnvioTimeout(t *testing.T) {
	e, n := gatewayTeste(t, "lento")
	_, latencia, err := e.Enviar(context.Background(), comandoTeste)
	if err == nil || n.Load() != 3 || latencia < 300*time.Millisecond {
		t.Fatalf("erro %v, pedidos %d, latência %s", err, n.Load(), latencia)
	}
}

func TestEnviadorSoAceitaHTTP(t *testing.T) {
	for _, u := range []string{"", "ftp://x", "http://", "localhost:8095"} {
		if _, err := NovoEnviador(u, relogio.Real()); err == nil {
			t.Errorf("%q devia ser recusado", u)
		}
	}
	e, _ := NovoEnviador("http://gw:8095", relogio.Real())
	if !strings.HasPrefix(e.base.String(), "http://gw:8095") {
		t.Fatal(e.base)
	}
}
