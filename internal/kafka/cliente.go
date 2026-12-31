// Package kafka dá aos serviços um produtor e um consumidor sobre o envelope comum (internal/mensagens).
// Usa franz-go. A criação automática de tópicos está desligada no broker: os tópicos vêm de scripts/criar_topicos.sh.
package kafka

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// UtilizadorAdmin é o superutilizador do Kafka. Só o usam as ferramentas de linha de comandos e os testes, nunca um
// serviço: cada serviço entra com o seu utilizador e as ACL de scripts/criar_acls.sh limitam-no.
const UtilizadorAdmin = "admin"

// Config são as opções comuns de produtores e consumidores.
type Config struct {
	Brokers   []string
	Origem    string          // componente, ex.: c1-aquisicao
	Instancia string          // hostname do contentor
	Log       *slog.Logger    // se nil, usa slog.Default()
	Relogio   relogio.Relogio // se nil, usa o relógio real

	// Utilizador e Senha de SASL/SCRAM. Vazios, vêm das variáveis de ambiente (ver credenciais).
	Utilizador string
	Senha      string
}

func (c Config) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.Default()
}

func (c Config) relogio() relogio.Relogio {
	if c.Relogio != nil {
		return c.Relogio
	}
	return relogio.Real()
}

// VariavelSenha devolve o nome da variável com a palavra-passe de um utilizador do Kafka, como está no .env:
// c1-aquisicao → KAFKA_SENHA_C1_AQUISICAO.
func VariavelSenha(utilizador string) string {
	return "KAFKA_SENHA_" + strings.ToUpper(strings.ReplaceAll(utilizador, "-", "_"))
}

// credenciais devolve o utilizador e a palavra-passe, por esta ordem:
//
//  1. Utilizador da Config, ou KAFKA_UTILIZADOR (é o que o compose.yaml define em cada serviço);
//  2. a Origem, se o ambiente tiver a palavra-passe dela (um serviço em `go run`, com o .env);
//  3. nada: ligação sem autenticação, para um broker sem SASL.
//
// A palavra-passe é Senha, KAFKA_SENHA (só com KAFKA_UTILIZADOR) ou KAFKA_SENHA_<UTILIZADOR>.
func (c Config) credenciais() (utilizador, senha string, err error) {
	switch {
	case c.Utilizador != "":
		utilizador, senha = c.Utilizador, c.Senha
	case config.Texto("KAFKA_UTILIZADOR", "") != "":
		utilizador, senha = config.Texto("KAFKA_UTILIZADOR", ""), config.Texto("KAFKA_SENHA", "")
	case config.Texto(VariavelSenha(c.Origem), "") != "":
		utilizador = c.Origem
	default:
		return "", "", nil
	}
	if senha == "" {
		senha = config.Texto(VariavelSenha(utilizador), "")
	}
	if senha == "" {
		return "", "", fmt.Errorf("falta a palavra-passe do utilizador %s do Kafka (%s): corre bash scripts/segredos_kafka.sh",
			utilizador, VariavelSenha(utilizador))
	}
	return utilizador, senha, nil
}

// NovoCliente cria um cliente franz-go com as opções comuns (brokers, identificação e autenticação). É o único sítio
// que cria clientes: quem precisar de um kgo.Client direto usa-o, para não ficar de fora da autenticação.
func (c Config) NovoCliente(extra ...kgo.Opt) (*kgo.Client, error) {
	utilizador, senha, err := c.credenciais()
	if err != nil {
		return nil, err
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(c.Brokers...),
		kgo.ClientID(c.Origem + "/" + c.Instancia),
	}
	if utilizador != "" {
		opts = append(opts, kgo.SASL(scram.Auth{User: utilizador, Pass: senha}.AsSha512Mechanism()))
	}
	return kgo.NewClient(append(opts, extra...)...)
}
