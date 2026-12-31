//go:build integracao

// Autenticação e ACL do Kafka (T38), contra o Kafka do Compose:
//
//	go test -tags=integracao ./internal/kafka/... -run Acl -v
//
// Os testes entram com os utilizadores dos serviços, com as palavras-passe do .env. Nenhuma publicação proibida chega
// a um tópico do sistema: o teste falha precisamente se chegar.
package kafka

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// configServico entra como um serviço, com a palavra-passe dele.
func configServico(t *testing.T, servico string) Config {
	cfg := configTeste(t)
	cfg.Utilizador = servico
	return cfg
}

func TestAclPublicacoesProibidas(t *testing.T) {
	casos := []struct{ servico, topico string }{
		{"c7-simulacao", mensagens.TopicoEstado}, // RNF10: a simulação não mexe na operação
		{"c7-simulacao", mensagens.TopicoAlocacoes},
		{"c7-simulacao", mensagens.TopicoPedidosBD},
		{"c7-simulacao", mensagens.TopicoComandosAtuacao},
		{"c1-aquisicao", mensagens.TopicoComandosAtuacao}, // RNF12: só o C4 pede atuação
		{"c8-atuacao", mensagens.TopicoComandosAtuacao},
		{"c0-gateway", mensagens.TopicoEstado},
	}
	for _, c := range casos {
		t.Run(c.servico+" em "+c.topico, func(t *testing.T) {
			prod, err := NovoProdutor(configServico(t, c.servico))
			if err != nil {
				t.Fatal(err)
			}
			defer prod.Fechar()
			ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancelar()
			_, err = prod.Publicar(ctx, c.topico, "teste-acl", "teste_acl", map[string]string{"teste": "acl"})
			if !errors.Is(err, kerr.TopicAuthorizationFailed) {
				t.Fatalf("erro = %v, esperado TOPIC_AUTHORIZATION_FAILED", err)
			}
		})
	}
}

// O C8 lê comandos-atuacao num grupo com o prefixo dele; outro serviço não. O grupo do teste não é o do serviço, para
// não lhe tirar as partições, e não faz commit.
func TestAclC8LeComandosAtuacao(t *testing.T) {
	ler := func(t *testing.T, servico, grupo string) (particoes int, err error) {
		atribuidas := make(chan int, 10)
		cl, err := configServico(t, servico).NovoCliente(kgo.ConsumerGroup(grupo), kgo.DisableAutoCommit(),
			kgo.ConsumeTopics(mensagens.TopicoComandosAtuacao),
			kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, p map[string][]int32) {
				atribuidas <- len(p[mensagens.TopicoComandosAtuacao])
			}))
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		// 5 s de leitura: o tópico pode estar vazio, por isso o que conta é não haver erros de autorização.
		ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		for ctx.Err() == nil {
			for _, e := range cl.PollFetches(ctx).Errors() {
				if !errors.Is(e.Err, context.DeadlineExceeded) {
					return particoes, e.Err
				}
			}
			select {
			case n := <-atribuidas:
				particoes += n
			default:
			}
		}
		return particoes, nil
	}

	sufixo := fmt.Sprint("-teste-acl-", time.Now().UnixNano())
	t.Cleanup(func() {
		cl, err := configTeste(t).NovoCliente()
		if err != nil {
			t.Error(err)
			return
		}
		defer cl.Close()
		ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelar()
		// O grupo pode já não existir (vazio e sem commits).
		if _, err := kadm.NewClient(cl).DeleteGroup(ctx, "c8-atuacao"+sufixo); err != nil && !errors.Is(err, kerr.GroupIDNotFound) {
			t.Errorf("apagar o grupo do teste: %v", err)
		}
	})

	n, err := ler(t, "c8-atuacao", "c8-atuacao"+sufixo)
	if err != nil || n != 2 {
		t.Fatalf("c8-atuacao: %d partições, erro %v; esperado 2 sem erro", n, err)
	}
	if _, err := ler(t, "c6-gestao-indicadores", "c6-gestao-indicadores"+sufixo); !errors.Is(err, kerr.TopicAuthorizationFailed) {
		t.Fatalf("c6-gestao-indicadores: erro = %v, esperado TOPIC_AUTHORIZATION_FAILED", err)
	}
	if _, err := ler(t, "c8-atuacao", "c4-alocacao"+sufixo); !errors.Is(err, kerr.GroupAuthorizationFailed) {
		t.Fatalf("c8-atuacao num grupo do C4: erro = %v, esperado GROUP_AUTHORIZATION_FAILED", err)
	}
}

// Sem credenciais, ou com a palavra-passe errada, o broker não responde a nada.
func TestAclSemCredenciaisValidasERecusado(t *testing.T) {
	base := configTeste(t) // carrega o .env
	ligar := func(opts ...kgo.Opt) error {
		cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(base.Brokers...)}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		return cl.Ping(ctx)
	}
	if err := ligar(); err == nil {
		t.Error("o broker aceitou uma ligação sem autenticação")
	}

	errada := base
	errada.Senha = "palavra-passe-errada"
	cl, err := errada.NovoCliente()
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelar()
	if err := cl.Ping(ctx); !errors.Is(err, kerr.SaslAuthenticationFailed) {
		t.Errorf("palavra-passe errada: erro = %v, esperado SASL_AUTHENTICATION_FAILED", err)
	}
}

// As ACL em vigor no broker, vistas pelo admin: quem pode escrever e ler os tópicos que provam o RNF10 e o RNF12.
func TestAclEmVigor(t *testing.T) {
	cl, err := configTeste(t).NovoCliente()
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancelar := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelar()
	filtro := kadm.NewACLs().AnyResource().Allow().AllowHosts().Deny().DenyHosts().Operations().
		ResourcePatternType(kadm.ACLPatternAny)
	resultados, err := kadm.NewClient(cl).DescribeACLs(ctx, filtro)
	if err != nil {
		t.Fatal(err)
	}
	var escreveAtuacao, leAtuacao, escreveC7 []string
	for _, r := range resultados {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
		for _, a := range r.Described {
			if a.Type != kmsg.ACLResourceTypeTopic {
				continue
			}
			if a.Pattern != kadm.ACLPatternLiteral || a.Name == "*" {
				t.Errorf("ACL de tópico demasiado larga: %s %s em %q (%s)", a.Principal, a.Operation, a.Name, a.Pattern)
			}
			if a.Name == mensagens.TopicoComandosAtuacao && a.Operation == kadm.OpWrite {
				escreveAtuacao = append(escreveAtuacao, a.Principal)
			}
			if a.Name == mensagens.TopicoComandosAtuacao && a.Operation == kadm.OpRead {
				leAtuacao = append(leAtuacao, a.Principal)
			}
			if a.Principal == "User:c7-simulacao" && a.Operation == kadm.OpWrite {
				escreveC7 = append(escreveC7, a.Name)
			}
		}
	}
	slices.Sort(escreveC7)
	for _, v := range []struct {
		nome              string
		obtido, esperados []string
	}{
		{"quem escreve em comandos-atuacao (RNF12)", escreveAtuacao, []string{"User:c4-alocacao"}},
		{"quem lê comandos-atuacao (RNF12)", leAtuacao, []string{"User:c8-atuacao"}},
		{"onde o C7 escreve (RNF10)", escreveC7, []string{mensagens.TopicoRespostasGestor, mensagens.TopicoSimulacaoResultados}},
	} {
		if !slices.Equal(v.obtido, v.esperados) {
			t.Errorf("%s: %v, esperado %v", v.nome, v.obtido, v.esperados)
		}
	}
}
