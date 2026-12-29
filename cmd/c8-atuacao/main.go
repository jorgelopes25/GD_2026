// c8-atuacao é o único componente que fala com equipamento, e só com painéis de sinalização (O2.1.3.d, D2). Lê os
// comandos do C4 em comandos-atuacao (grupo c8-atuacao), recusa tudo o que não for um atuador SINALIZACAO ativo da
// topologia (RNF12: nunca cancelas, barreiras ou sensores), envia ao gateway dos painéis e publica a confirmação em
// confirmacoes-atuacao.
//
// Topologia: configuracao lido até ao fim e seguido depois. O endereço do gateway vem só de URL_EMULADOR; nada nas
// mensagens escolhe para onde se envia.
//
//	PORTA_SAUDE=8008 URL_EMULADOR=http://localhost:8095 go run ./cmd/c8-atuacao
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// grupoComandos é o grupo de consumidores de comandos-atuacao.
const grupoComandos = "c8-atuacao"

func main() {
	servico.Executar("c8-atuacao", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	gw, err := NovoEnviador(config.Texto("URL_EMULADOR", "http://localhost:8095"), b.Relogio)
	if err != nil {
		return err
	}
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	ligacao, cancelar := context.WithTimeout(ctx, 10*time.Second)
	err = prod.Ligar(ligacao)
	cancelar()
	if err != nil {
		return err
	}
	at := NovaAtuacao(prod, gw, b.Relogio, b.Log, b.Metricas)
	avisar := func(m kafka.Mensagem, err error) {
		if err != nil {
			b.Log.Warn("configuração ignorada", "posicao", m.Posicao, "erro", err)
		}
	}

	carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
	pos, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao},
		func(m kafka.Mensagem) error { avisar(m, at.AplicarConfiguracao(m.Envelope)); return nil })
	cancelarCarga()
	if err != nil {
		return fmt.Errorf("carregar configuracao: %w", err)
	}
	consConfig, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(pos))
	if err != nil {
		return err
	}
	defer consConfig.Fechar()
	consComandos, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoComandosAtuacao}, kafka.ComGrupo(grupoComandos))
	if err != nil {
		return err
	}
	defer consComandos.Fechar()

	at.mu.Lock()
	n := len(at.atuadores)
	at.mu.Unlock()
	b.Log.Info("C8 pronto", "atuadores", n, "gateway", gw.base.Redacted())
	b.MarcarPronto()
	return servico.CorrerPartes(ctx, map[string]func(context.Context) error{
		"configuracao": func(ctx context.Context) error {
			return consConfig.Executar(ctx, func(_ context.Context, m kafka.Mensagem) error {
				avisar(m, at.AplicarConfiguracao(m.Envelope))
				return nil
			})
		},
		"comandos": func(ctx context.Context) error {
			return consComandos.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error { return at.TratarComando(ctx, m.Envelope) })
		},
	})
}
