package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// servidorTeste responde com os códigos pela ordem dada, e 200 quando acabam; regista os pedidos.
type servidorTeste struct {
	mu       sync.Mutex
	codigos  []int
	corpos   [][]byte
	tipos    []string
	chamadas int
}

func (s *servidorTeste) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	corpo, _ := io.ReadAll(r.Body)
	s.corpos = append(s.corpos, corpo)
	s.tipos = append(s.tipos, r.Header.Get("Content-Type"))
	codigo := http.StatusOK
	if s.chamadas < len(s.codigos) {
		codigo = s.codigos[s.chamadas]
	}
	s.chamadas++
	w.WriteHeader(codigo)
}

func TestHTTPEnviaOCorpoEmJSON(t *testing.T) {
	p := planoSemFalhas(t)
	srv := &servidorTeste{}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	tr := novoHTTP(ts.URL, logSilencioso())
	m := p.Mensagens[0]
	if r, err := tr.Enviar(context.Background(), m); err != nil || r != resultadoEntregue {
		t.Fatalf("Enviar = %v, %v; esperado entregue", r, err)
	}
	if string(srv.corpos[0]) != string(m.Corpo) {
		t.Fatalf("corpo enviado %s; esperado %s", srv.corpos[0], m.Corpo)
	}
	if srv.tipos[0] != "application/json" {
		t.Fatalf("Content-Type = %q", srv.tipos[0])
	}
}

func TestHTTPRepeteEmErroDoServidor(t *testing.T) {
	p := planoSemFalhas(t)
	srv := &servidorTeste{codigos: []int{500, 503}} // depois disto, 200
	ts := httptest.NewServer(srv)
	defer ts.Close()

	tr := novoHTTP(ts.URL, logSilencioso())
	if r, err := tr.Enviar(context.Background(), p.Mensagens[0]); err != nil || r != resultadoEntregue {
		t.Fatalf("Enviar = %v, %v; esperado entregue à 3.ª tentativa", r, err)
	}
	if srv.chamadas != 3 {
		t.Fatalf("tentativas = %d; esperado 3", srv.chamadas)
	}
}

func TestHTTPNaoRepeteRecusaDo4xx(t *testing.T) {
	p := planoSemFalhas(t)
	srv := &servidorTeste{codigos: []int{400}}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	tr := novoHTTP(ts.URL, logSilencioso())
	if r, err := tr.Enviar(context.Background(), p.Mensagens[0]); err != nil || r != resultadoRecusado {
		t.Fatalf("Enviar = %v, %v; esperado recusado sem erro", r, err)
	}
	if srv.chamadas != 1 {
		t.Fatalf("tentativas = %d; um 4xx não se repete", srv.chamadas)
	}
}

func TestHTTPDesisteDepoisDeTresTentativas(t *testing.T) {
	p := planoSemFalhas(t)
	srv := &servidorTeste{codigos: []int{500, 500, 500, 500}}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	tr := novoHTTP(ts.URL, logSilencioso())
	if _, err := tr.Enviar(context.Background(), p.Mensagens[0]); err == nil {
		t.Fatal("devia devolver erro depois de três tentativas")
	}
	if srv.chamadas != 3 {
		t.Fatalf("tentativas = %d; esperado 3", srv.chamadas)
	}
}

func TestFicheiroTemUmaLinhaPorMensagemComOCorpoBruto(t *testing.T) {
	p := planoSemFalhas(t)
	// Uma mensagem corrompida, para cobrir a linha com evento_bruto.
	corromper(&p.Mensagens[0], 3)

	caminho := filepath.Join(t.TempDir(), "saida.jsonl")
	tr, err := novoFicheiro(caminho)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Mensagens {
		if _, err := tr.Enviar(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	if err := tr.Fechar(); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	n := 0
	for s.Scan() {
		var l linhaFicheiro
		if err := json.Unmarshal(s.Bytes(), &l); err != nil {
			t.Fatalf("linha %d não é JSON: %v", n+1, err)
		}
		if l.EnviarEm == "" {
			t.Fatalf("linha %d sem enviar_em", n+1)
		}
		if n == 0 && (l.EventoBruto == nil || l.Evento != nil) {
			t.Fatal("a primeira linha é um evento corrompido: devia vir como evento_bruto")
		}
		n++
	}
	if n != len(p.Mensagens) {
		t.Fatalf("linhas = %d; esperado %d", n, len(p.Mensagens))
	}
}

func TestEnviarTudoSemEsperaEnviaTudoECONTA(t *testing.T) {
	p := planoSemFalhas(t)
	tr, err := novoFicheiro(filepath.Join(t.TempDir(), "saida.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	cont := NovosContadores()
	if err := enviarTudo(context.Background(), p, tr, relogio.Real(), 1, true, logSilencioso(), cont); err != nil {
		t.Fatal(err)
	}
	tr.Fechar()
	inst := cont.Instantaneo()
	if inst["enviados"] != len(p.Mensagens) {
		t.Fatalf("enviados = %v; esperado %d", inst["enviados"], len(p.Mensagens))
	}
	if inst["erros"] != 0 {
		t.Fatalf("erros = %v", inst["erros"])
	}
}

func TestEnviarTudoParaComCancelamento(t *testing.T) {
	p := planoSemFalhas(t)
	tr, err := novoFicheiro(filepath.Join(t.TempDir(), "saida.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Fechar()
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar() // já cancelado: não envia nada, não espera pelo relógio
	if err := enviarTudo(ctx, p, tr, relogio.Real(), 1, false, logSilencioso(), NovosContadores()); err == nil {
		t.Fatal("com o contexto cancelado devia devolver erro")
	}
}
