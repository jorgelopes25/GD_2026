package servico

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/registo"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

func novaBase(t *testing.T) *Base {
	t.Helper()
	t.Setenv("PORTA_SAUDE", "0")
	cfg := config.CarregarComum("teste")
	return &Base{Cfg: cfg, Log: registo.Novo("teste", cfg.Instancia, "error"), Metricas: metricas.Novo(), Relogio: relogio.Real()}
}

func obter(t *testing.T, endereco, caminho string) (int, string) {
	t.Helper()
	_, porta, err := net.SplitHostPort(endereco)
	if err != nil {
		t.Fatalf("endereço inválido %q: %v", endereco, err)
	}
	r, err := http.Get("http://127.0.0.1:" + porta + caminho)
	if err != nil {
		t.Fatalf("GET %s: %v", caminho, err)
	}
	defer r.Body.Close()
	corpo, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(corpo)
}

func TestSaudeRespondeCincoZeroTresAteFicarPronto(t *testing.T) {
	b := novaBase(t)
	servidor, endereco, err := iniciarSaude(b)
	if err != nil {
		t.Fatal(err)
	}
	defer servidor.Close()

	if codigo, corpo := obter(t, endereco, "/saude"); codigo != http.StatusServiceUnavailable {
		t.Fatalf("/saude antes de ficar pronto = %d %s; esperado 503", codigo, corpo)
	}
	b.MarcarPronto()
	codigo, corpo := obter(t, endereco, "/saude")
	if codigo != http.StatusOK {
		t.Fatalf("/saude depois de pronto = %d; esperado 200", codigo)
	}
	var estado map[string]string
	json.Unmarshal([]byte(corpo), &estado)
	if estado["estado"] != "pronto" {
		t.Errorf("corpo de /saude = %s", corpo)
	}
}

func TestMetricasDevolveOsContadores(t *testing.T) {
	b := novaBase(t)
	b.Metricas.Contador("recebidos").Somar(3)
	servidor, endereco, err := iniciarSaude(b)
	if err != nil {
		t.Fatal(err)
	}
	defer servidor.Close()

	codigo, corpo := obter(t, endereco, "/metricas")
	if codigo != http.StatusOK {
		t.Fatalf("/metricas = %d", codigo)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(corpo), &m); err != nil {
		t.Fatalf("corpo de /metricas não é JSON: %v", err)
	}
	if m["recebidos"] != 3.0 {
		t.Errorf("recebidos = %v", m["recebidos"])
	}
}

func TestCorrerTerminaComZeroQuandoArranqueTermina(t *testing.T) {
	if codigo := correr("teste", func(ctx context.Context, b *Base) error {
		b.MarcarPronto()
		return nil
	}); codigo != 0 {
		t.Errorf("código = %d, esperado 0", codigo)
	}
}

func TestCorrerTrataCancelamentoComoParagemNormal(t *testing.T) {
	if codigo := correr("teste", func(ctx context.Context, b *Base) error {
		return context.Canceled
	}); codigo != 0 {
		t.Errorf("código = %d, esperado 0 para context.Canceled", codigo)
	}
}

func TestCorrerDevolveUmEErroDeArranque(t *testing.T) {
	if codigo := correr("teste", func(ctx context.Context, b *Base) error {
		return errors.New("falha de teste")
	}); codigo != 1 {
		t.Errorf("código = %d, esperado 1", codigo)
	}
}

func TestCorrerTerminaComUmSeAPortaEstiverOcupada(t *testing.T) {
	ocupada, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ocupada.Close()
	porta := ocupada.Addr().(*net.TCPAddr).Port
	t.Setenv("PORTA_SAUDE", strconv.Itoa(porta))

	if codigo := correr("teste", func(ctx context.Context, b *Base) error {
		t.Error("arrancar não devia ser chamado com a porta ocupada")
		return nil
	}); codigo != 1 {
		t.Errorf("código = %d, esperado 1", codigo)
	}
}
