//go:build integracao

package integracao

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// espacoSonda é o lugar que o TestMain usa para confirmar que um evento atravessa C1 → C2 → C0. Nenhum teste o usa.
const espacoSonda = "LUG040"

// TestMain espera pelos serviços (o script já esperou pelo healthcheck do Compose, mas um serviço pronto ainda pode
// não ter a topologia), entra no C0 como Gestor e só então corre os testes.
func TestMain(m *testing.M) {
	a, err := novoAmbiente()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ambiente:", err)
		os.Exit(1)
	}
	amb = a
	if err := prepararServicos(a); err != nil {
		fmt.Fprintln(os.Stderr, "serviços:", err)
		a.fechar()
		os.Exit(1)
	}
	codigo := m.Run()
	a.fechar()
	os.Exit(codigo)
}

// prepararServicos espera pelo C0 e pelo C1, abre a sessão e espera que um evento de sonda chegue ao mapa.
func prepararServicos(a *Ambiente) error {
	inicio := time.Now()
	if !esperar(2*time.Minute, func() bool {
		r, err := http.Get(urlC0 + "/saude")
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == http.StatusOK
	}) {
		return fmt.Errorf("o C0 não respondeu em %s/saude", urlC0)
	}
	if !esperar(2*time.Minute, func() bool {
		r, err := http.Post(urlC1+"/eventos", "application/json", bytes.NewReader([]byte("[]")))
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == http.StatusAccepted
	}) {
		return fmt.Errorf("o C1 não respondeu em %s/eventos", urlC1)
	}
	// O utilizador inicial e as sessões vivem no C9: o login só passa quando o C9 responde.
	var ultimo error
	if !esperar(time.Minute, func() bool { ultimo = a.entrar(); return ultimo == nil }) {
		return fmt.Errorf("login no C0: %w", ultimo)
	}

	// Sonda: o C1 só aceita a fonte depois de ler a topologia do C3, e o C2 só aplica depois de arrancar. Uma sonda
	// enviada cedo demais fica SENSOR_DESCONHECIDO; por isso manda-se uma nova a cada 10 s até uma chegar ao C0.
	t := &testeSonda{}
	var sonda, ultimaFalha string
	var tipo mensagens.TipoEvento
	var esperado mensagens.EstadoEspaco
	ultimaEnviada := time.Time{}
	ok := esperar(3*time.Minute, func() bool {
		if time.Since(ultimaEnviada) >= 10*time.Second {
			// Alterna: um evento com o estado que o espaço já tem seria um heartbeat e não mudava o último evento.
			tipo, esperado = mensagens.EventoOcupacao, mensagens.EspacoOcupado
			if e, ok := a.espaco(t, espacoSonda); ok && e.Estado == mensagens.EspacoOcupado {
				tipo, esperado = mensagens.EventoLibertacao, mensagens.EspacoLivre
			}
			sonda = a.novoID("SONDA")
			a.enviar(t, eventoSensor(sonda, "SENSOR-"+espacoSonda, espacoSonda, tipo, time.Now().Add(-500*time.Millisecond)))
			ultimaEnviada = time.Now()
		}
		chegou := a.espacoCom(t, espacoSonda, esperado, sonda)
		if t.falhou != "" { // falha passageira (ex. o C0 a arrancar): tenta outra vez no passo seguinte
			ultimaFalha, t.falhou = t.falhou, ""
			return false
		}
		return chegou
	})
	if !ok {
		return fmt.Errorf("a sonda %s não chegou ao mapa do C0 (C1 → C2 → C0); última falha: %q", sonda, ultimaFalha)
	}
	fmt.Printf("serviços prontos em %.1f s (sonda %s no %s)\n", time.Since(inicio).Seconds(), sonda, espacoSonda)
	return nil
}

// testeSonda deixa usar os auxiliares (que recebem um testing.TB) fora de um teste: guarda a primeira falha.
type testeSonda struct {
	testing.TB
	falhou string
}

func (s *testeSonda) Helper()                      {}
func (s *testeSonda) Logf(string, ...any)          {}
func (s *testeSonda) Fatalf(f string, args ...any) { s.Errorf(f, args...) }
func (s *testeSonda) Errorf(f string, args ...any) {
	if s.falhou == "" {
		s.falhou = fmt.Sprintf(f, args...)
	}
}
