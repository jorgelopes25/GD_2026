//go:build integracao

package gestor

// Contra o Kafka do Compose. Usa comandos-gestor e respostas-gestor: pára o C3/C4/C6/C7 se estiverem a correr
// com o mesmo prefixo (este teste usa "teste-t22.").

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const prefixoTeste = "teste-t22."

func configTeste(origem, instancia string) kafka.Config {
	brokers := "localhost:9094"
	if v := os.Getenv("KAFKA_BROKERS"); v != "" {
		brokers = v
	}
	config.CarregarEnv("../../.env") // palavra-passe do admin: o grupo e o serviço deste teste não têm ACL
	return kafka.Config{Brokers: strings.Split(brokers, ","), Origem: origem, Instancia: instancia, Utilizador: kafka.UtilizadorAdmin}
}

func TestComandoDoGestorAChegaAoServicoERespondeDeVolta(t *testing.T) {
	grupo := fmt.Sprintf("teste-t22-%d", time.Now().UnixNano())
	tratadores := map[string]TratadorComando{
		prefixoTeste + "eco": func(_ context.Context, c mensagens.ComandoGestor) mensagens.RespostaGestor {
			return Ok(map[string]string{"recebido": string(c.Parametros)})
		},
	}
	ctxServidor, parar := context.WithCancel(context.Background())
	defer parar()
	fim := make(chan error, 1)
	go func() { fim <- Servir(ctxServidor, configTeste("eco-svc", "eco-1"), grupo, prefixoTeste, tratadores) }()

	cli, err := NovoCliente(configTeste("c0-gateway", "c0-t22"))
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Fechar()

	// Espera até o serviço estar a consumir (o grupo é novo).
	ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelar()
	var r mensagens.RespostaGestor
	for {
		r, err = cli.Enviar(ctx, prefixoTeste+"eco", "gestor-1", map[string]int{"n": 7})
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("o serviço não respondeu: %v", err)
		}
	}
	if !r.Sucesso {
		t.Fatalf("resposta = %+v", r)
	}
	var dados map[string]string
	json.Unmarshal(r.Dados, &dados)
	if !strings.Contains(dados["recebido"], `"n":7`) {
		t.Fatalf("o serviço recebeu %q", dados["recebido"])
	}

	// Comando com o prefixo mas sem tratador: INVALIDO.
	r, err = cli.Enviar(ctx, prefixoTeste+"nao-existe", "gestor-1", nil)
	if err != nil || r.Codigo != mensagens.CodigoInvalido {
		t.Fatalf("sem tratador: resposta %+v, erro %v", r, err)
	}

	// Comando de outro prefixo: este serviço não responde, por isso o pedido expira.
	curto, cancelarCurto := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelarCurto()
	if _, err := cli.Enviar(curto, "outro-prefixo.x", "gestor-1", nil); err == nil {
		t.Fatal("um comando de outro prefixo não pode ter resposta deste serviço")
	}

	parar()
	<-fim
}
