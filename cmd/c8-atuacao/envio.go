package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const (
	timeoutEnvio    = 2 * time.Second
	tentativasEnvio = 3
	esperaEnvio     = 500 * time.Millisecond
	maxRespostaEnv  = 64 << 10
)

// corpoPainel é o que o gateway dos painéis recebe.
type corpoPainel struct {
	ComandoID string                      `json:"comando_id"`
	Estado    mensagens.EstadoSinalizacao `json:"estado"`
	Texto     string                      `json:"texto"`
	Versao    int64                       `json:"versao"`
}

// Enviador fala com o gateway dos painéis. O endereço vem só da configuração (URL_EMULADOR); o id do atuador entra
// no caminho escapado, e só depois de a guarda o aceitar.
type Enviador struct {
	base    *url.URL
	cliente *http.Client
	rel     relogio.Relogio
	timeout time.Duration // por tentativa
	espera  time.Duration // entre tentativas
}

// NovoEnviador valida o endereço base (http ou https, com anfitrião).
func NovoEnviador(base string, rel relogio.Relogio) (*Enviador, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("URL_EMULADOR inválido: %q", base)
	}
	return &Enviador{base: u, cliente: &http.Client{}, rel: rel, timeout: timeoutEnvio, espera: esperaEnvio}, nil
}

// Enviar faz POST {base}/paineis/{atuador_id} até 3 vezes, com 500 ms entre tentativas e 2 s de timeout cada.
// Devolve o estado lido pelo painel e a latência desde a primeira tentativa.
func (e *Enviador) Enviar(ctx context.Context, cmd mensagens.ComandoAtuacao) (mensagens.EstadoSinalizacao, time.Duration, error) {
	corpo, err := json.Marshal(corpoPainel{ComandoID: cmd.ComandoID, Estado: cmd.EstadoDesejado, Texto: cmd.Texto, Versao: cmd.Versao})
	if err != nil {
		return "", 0, err
	}
	destino := strings.TrimRight(e.base.String(), "/") + "/paineis/" + url.PathEscape(cmd.AtuadorID)
	inicio := e.rel.Agora()
	var ultimo error
	for i := range tentativasEnvio {
		if i > 0 {
			select {
			case <-ctx.Done():
				return "", e.rel.Agora().Sub(inicio), ctx.Err()
			case <-e.rel.Apos(e.espera):
			}
		}
		lido, err := e.tentar(ctx, destino, corpo)
		if err == nil {
			return lido, e.rel.Agora().Sub(inicio), nil
		}
		ultimo = err
	}
	return "", e.rel.Agora().Sub(inicio), fmt.Errorf("%d tentativas: %w", tentativasEnvio, ultimo)
}

func (e *Enviador) tentar(ctx context.Context, destino string, corpo []byte) (mensagens.EstadoSinalizacao, error) {
	ctx, cancelar := context.WithTimeout(ctx, e.timeout)
	defer cancelar()
	pedido, err := http.NewRequestWithContext(ctx, http.MethodPost, destino, bytes.NewReader(corpo))
	if err != nil {
		return "", err
	}
	pedido.Header.Set("Content-Type", "application/json")
	resp, err := e.cliente.Do(pedido)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	dados, err := io.ReadAll(io.LimitReader(resp.Body, maxRespostaEnv))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway respondeu %d", resp.StatusCode)
	}
	var r struct {
		EstadoLido mensagens.EstadoSinalizacao `json:"estado_lido"`
	}
	if err := json.Unmarshal(dados, &r); err != nil || !r.EstadoLido.Valido() {
		return "", fmt.Errorf("resposta do gateway inválida")
	}
	return r.EstadoLido, nil
}
