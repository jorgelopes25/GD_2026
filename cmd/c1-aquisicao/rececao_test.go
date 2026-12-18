package main

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const eventoValido = `{"evento_id":"EVT001","fonte_id":"SENSOR-CAIS01","espaco_id":"CAIS01","viatura_id":null,"tipo_evento":"OCUPACAO","estado":"OCUPADO","timestamp":"2026-12-17T09:30:00Z"}`

// receptorDeTeste monta a receção com um canal de capacidade cap e devolve também o registo de métricas.
func receptorDeTeste(cap, tamanhoMax int) (*Rececao, chan Item, *metricas.Registo) {
	canal := make(chan Item, cap)
	reg := metricas.Novo()
	rec := novaRececao(canal, tamanhoMax, relogio.Real(), reg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return rec, canal, reg
}

func pedidoPost(rec *Rececao, corpo string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/eventos", strings.NewReader(corpo))
	rec.Handler().ServeHTTP(w, r)
	return w
}

func TestHTTPUmObjetoEUmItemNoCanal(t *testing.T) {
	rec, canal, _ := receptorDeTeste(10, 8192)
	w := pedidoPost(rec, eventoValido)
	if w.Code != http.StatusAccepted {
		t.Fatalf("estado %d; esperado 202", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"aceites":1`) {
		t.Fatalf("corpo da resposta = %s", w.Body.String())
	}
	if len(canal) != 1 {
		t.Fatalf("itens no canal = %d; esperado 1", len(canal))
	}
	if it := <-canal; string(it.Bruto) != eventoValido {
		t.Fatalf("o item devia trazer o corpo exato que chegou")
	}
}

func TestHTTPListaDeTresDaTresItens(t *testing.T) {
	rec, canal, _ := receptorDeTeste(10, 8192)
	w := pedidoPost(rec, "["+eventoValido+","+eventoValido+","+eventoValido+"]")
	if w.Code != http.StatusAccepted {
		t.Fatalf("estado %d", w.Code)
	}
	if len(canal) != 3 {
		t.Fatalf("itens no canal = %d; esperado 3", len(canal))
	}
}

func TestHTTPJSONInvalidoSegueComoItem(t *testing.T) {
	rec, canal, _ := receptorDeTeste(10, 8192)
	if w := pedidoPost(rec, "{nao json"); w.Code != http.StatusAccepted {
		t.Fatalf("estado %d; esperado 202 (a anomalia é do validador)", w.Code)
	}
	if len(canal) != 1 {
		t.Fatalf("itens no canal = %d; esperado 1", len(canal))
	}
}

func TestHTTPAcimaDoLimiteDa413(t *testing.T) {
	rec, canal, reg := receptorDeTeste(10, 50)
	if w := pedidoPost(rec, eventoValido); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("objeto de %d bytes com limite 50: estado %d; esperado 413", len(eventoValido), w.Code)
	}
	if len(canal) != 0 {
		t.Fatal("um corpo recusado não pode chegar ao canal")
	}
	if reg.Contador("rejeitados_tamanho").Valor() != 1 {
		t.Fatal("rejeitados_tamanho devia contar 1")
	}
}

func TestListaPodeSerCentenasDeVezesMaiorQueOObjeto(t *testing.T) {
	// Limite de 250 bytes para objetos: cada evento tem ~200 bytes, por isso uma lista de dois só passa com o limite × 100.
	rec, canal, _ := receptorDeTeste(10, 250)
	corpo := "[" + eventoValido + "," + eventoValido + "]"
	if w := pedidoPost(rec, corpo); w.Code != http.StatusAccepted {
		t.Fatalf("lista de %d bytes com limite de objeto 250: estado %d; esperado 202", len(corpo), w.Code)
	}
	if len(canal) != 2 {
		t.Fatalf("itens = %d; esperado 2", len(canal))
	}
}

func TestCanalCheioDa503ComRetryAfter(t *testing.T) {
	rec, _, reg := receptorDeTeste(1, 8192)
	if w := pedidoPost(rec, eventoValido); w.Code != http.StatusAccepted {
		t.Fatalf("primeiro pedido: estado %d", w.Code)
	}
	w := pedidoPost(rec, eventoValido)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("canal cheio: estado %d; esperado 503", w.Code)
	}
	if w.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After = %q; esperado 1", w.Header().Get("Retry-After"))
	}
	if reg.Contador("canal_cheio").Valor() != 1 {
		t.Fatal("canal_cheio devia contar 1")
	}
}

func TestUDPDatagramaValidoChegaAoCanal(t *testing.T) {
	rec, canal, reg := receptorDeTeste(10, 8192)
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fim := make(chan struct{})
	go func() { rec.OuvirUDP(conn); close(fim) }()

	cliente, err := net.Dial("udp", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer cliente.Close()
	cliente.Write([]byte(eventoValido))

	select {
	case it := <-canal:
		if string(it.Bruto) != eventoValido {
			t.Fatalf("datagrama = %s", it.Bruto)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("o datagrama não chegou ao canal")
	}
	conn.Close()
	<-fim
	if reg.Contador("recebidos_udp").Valor() != 1 {
		t.Fatal("recebidos_udp devia contar 1")
	}
}

func TestUDPAcimaDoLimiteEDescartado(t *testing.T) {
	rec, canal, reg := receptorDeTeste(10, 40)
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fim := make(chan struct{})
	go func() { rec.OuvirUDP(conn); close(fim) }()
	cliente, _ := net.Dial("udp", conn.LocalAddr().String())
	defer cliente.Close()
	cliente.Write(bytes.Repeat([]byte("x"), 200))

	deadline := time.Now().Add(3 * time.Second)
	for reg.Contador("rejeitados_tamanho").Valor() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	conn.Close()
	<-fim
	if reg.Contador("rejeitados_tamanho").Valor() != 1 {
		t.Fatal("datagrama acima do limite devia ser contado como rejeitado")
	}
	if len(canal) != 0 {
		t.Fatal("datagrama acima do limite não pode chegar ao canal")
	}
}

