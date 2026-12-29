// c6-gestao-indicadores regista as anomalias, calcula os indicadores, avalia as regras de alerta e trata as
// exportações. Cada parte corre na sua goroutine; as tarefas seguintes acrescentam as suas (T32 alertas,
// T34 exportação).
//
// Indicadores (T31): a cada PERIODO_INDICADORES (60s) calcula a utilização na JANELA_INDICADORES (60m) que
// termina agora e compara-a com a janela anterior; grava o lote no C9 e publica cada valor em indicadores. Uma parte que falhe termina o serviço, e o Compose reinicia-o.
//
//	PORTA_SAUDE=8006 go run ./cmd/c6-gestao-indicadores
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c6-gestao-indicadores", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	periodo := config.Duracao("PERIODO_INDICADORES", 60*time.Second)
	duracao := config.Duracao("JANELA_INDICADORES", 60*time.Minute)
	if periodo <= 0 || duracao <= 0 || duracao < periodo {
		return fmt.Errorf("PERIODO_INDICADORES (%s) e JANELA_INDICADORES (%s) têm de ser positivos, com a janela ≥ período", periodo, duracao)
	}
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

	// A janela reconstrói-se dos tópicos: a topologia inteira, e os outros desde duas janelas atrás (a janela
	// atual e a anterior, para a comparação). Só depois de ler até ao fim é que o cálculo arranca, para não
	// gravar indicadores feitos com metade dos dados.
	janela := NovaJanela()
	tratar := func(m kafka.Mensagem) error {
		if err := janela.Aplicar(m.Topico, m.Envelope); err != nil {
			b.Log.Warn("mensagem ignorada nos indicadores", "topico", m.Topico, "posicao", m.Posicao, "erro", err)
		}
		return nil
	}
	carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelarCarga()
	posConfig, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao}, tratar)
	if err != nil {
		return fmt.Errorf("carregar configuracao: %w", err)
	}
	fontes := []string{mensagens.TopicoEstado, mensagens.TopicoEventosValidados, mensagens.TopicoAlocacoes, mensagens.TopicoAnomalias}
	desde := b.Relogio.Agora().Add(-2 * duracao)
	posFontes, err := kafka.CarregarDesdeInstante(carga, kcfg, fontes, desde, tratar)
	if err != nil {
		return fmt.Errorf("reconstruir a janela desde %s: %w", desde.UTC().Format(time.RFC3339), err)
	}
	cancelarCarga()
	seguirConfig, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(posConfig))
	if err != nil {
		return err
	}
	defer seguirConfig.Fechar()
	seguirFontes, err := kafka.NovoConsumidor(kcfg, fontes, kafka.ComPosicoes(posFontes))
	if err != nil {
		return err
	}
	defer seguirFontes.Fechar()
	calculador := NovoCalculador(janela, bd, prod, b.Relogio, b.Log, b.Metricas, periodo, duracao)
	tratarSeguido := func(_ context.Context, m kafka.Mensagem) error { return tratar(m) }

	registo := NovoRegistoAnomalias(bd, b.Log, b.Metricas)
	anomalias, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoAnomalias}, kafka.ComGrupo(grupoAnomalias))
	if err != nil {
		return err
	}
	defer anomalias.Fechar()
	comandos := &Comandos{bd: bd, log: b.Log}

	d := janela.Copia()
	b.Log.Info("C6 pronto", "espacos", len(d.Espacos), "periodo", periodo.String(), "janela", duracao.String(),
		"entradas", len(d.Entradas), "atribuicoes", len(d.Atribuicoes), "anomalias", len(d.Anomalias))
	b.MarcarPronto()
	return servico.CorrerPartes(ctx, map[string]func(context.Context) error{
		"anomalias":    func(ctx context.Context) error { return anomalias.Executar(ctx, registo.Tratar) },
		"configuracao": func(ctx context.Context) error { return seguirConfig.Executar(ctx, tratarSeguido) },
		"janela":       func(ctx context.Context) error { return seguirFontes.Executar(ctx, tratarSeguido) },
		"indicadores":  calculador.Executar,
		"comandos": func(ctx context.Context) error {
			return gestor.Servir(ctx, kcfg, grupoComandos, prefixoComandos, comandos.tratadores())
		},
	})
}
