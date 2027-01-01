// c7-simulacao responde ao "e se" do Gestor (P7): mais chegadas, cais fechados, atrasos na partida. Parte de uma
// fotografia do terminal, tirada dos tópicos configuracao, estado e escalas, e corre um motor de eventos discretos com
// as regras de atribuição do C4 (internal/alocacao).
//
// Isolamento (RNF10): grava só na instância MySQL de simulação e publica só em simulacao-resultados e
// respostas-gestor. Não usa o C9 nem tem credenciais da instância operacional.
// Reprodutibilidade (RNF11): a mesma referência, os mesmos parâmetros e a mesma semente dão o mesmo resultado.
//
//	PORTA_SAUDE=8007 go run ./cmd/c7-simulacao
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c7-simulacao", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	// O prazo é menor do que o do C0 (comPrazoLongo), para o Gestor receber a explicação em vez de um 504.
	prazoFotografia := config.Duracao("TIMEOUT_FOTOGRAFIA", 45*time.Second)
	dsn := config.Texto("MYSQL_DSN_SIMULACAO", "c7:"+config.Texto("C7_DB_PASSWORD", "")+"@tcp(localhost:3307)/simulacao?parseTime=true&loc=UTC")

	ligacao, cancelar := context.WithTimeout(ctx, 10*time.Second)
	defer cancelar()
	repo, err := NovoRepositorioMySQL(ligacao, dsn)
	if err != nil {
		return err
	}
	defer repo.Fechar()
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	if err := prod.Ligar(ligacao); err != nil {
		return err
	}
	if n, err := repo.FalharInterrompidas(ligacao); err != nil {
		return fmt.Errorf("limpar execuções interrompidas: %w", err)
	} else if n > 0 {
		b.Log.Warn("simulações interrompidas pela paragem do serviço, agora FALHADO", "cenarios", n)
	}
	cancelar()

	servicoCtx, pararExecucoes := context.WithCancel(ctx)
	executor := NovoExecutor(repo, produtorRestrito{prod}, b.Relogio, b.Log, b.Metricas)
	defer executor.Esperar() // antes de fechar o repositório e o produtor
	defer pararExecucoes()

	comandos := &Comandos{servico: servicoCtx, repo: repo, executor: executor, rel: b.Relogio, log: b.Log,
		fotografar: func(ctx context.Context) (Fotografia, Posicoes, error) {
			ctx, cancelar := context.WithTimeout(ctx, prazoFotografia)
			defer cancelar()
			return fotografarTopicos(ctx, kcfg, b)
		}}
	b.MarcarPronto()
	return gestor.Servir(ctx, kcfg, grupoComandos, prefixoComandos, comandos.tratadores())
}

// fotografarTopicos lê os três tópicos desde o início até às marcas de água atuais.
func fotografarTopicos(ctx context.Context, kcfg kafka.Config, b *servico.Base) (Fotografia, Posicoes, error) {
	f := NovoFotografo()
	topicos := []string{mensagens.TopicoConfiguracao, mensagens.TopicoEstado, mensagens.TopicoEscalas}
	pos, err := kafka.CarregarAteAoFim(ctx, kcfg, topicos, func(m kafka.Mensagem) error {
		if err := f.Aplicar(m.Envelope); err != nil {
			b.Log.Warn("mensagem ignorada na fotografia", "topico", m.Topico, "posicao", m.Posicao, "erro", err)
		}
		return nil
	})
	if err != nil {
		return Fotografia{}, nil, err
	}
	foto, err := f.Fotografar(b.Relogio.Agora())
	return foto, pos, err
}
