// c2-estado-virtual aplica eventos ao estado do parque.
// Consome eventos-validados, aplica máquina de estados por espaço,
// persiste em C9 e publica em estado (único escritor: CQRS).
//
//	C2_KAFKA_BROKERS=localhost:9092 go run ./cmd/c2-estado-virtual
package main

import (
	"context"
	"os"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c2-estado-virtual", correr)
}

// correr liga o consumidor de eventos, o aplicador e o publicador de estado.
func correr(ctx context.Context, b *servico.Base) error {
	// Nota: Esta é uma implementação estrutural. A integração completa requer:
	// 1. Consumidor Kafka (ComPosicoes) para eventos-validados
	// 2. Carregamento de topologia (Kafka configuracao)
	// 3. Integração com C9 (estado.registar_transicao com transações)
	// 4. Publicação em estado e anomalias
	// 5. Tratamento de duplicados e conflitos (versão otimista)

	kcfg := kafka.Config{
		Brokers:   b.Cfg.KafkaBrokers,
		Origem:    b.Cfg.Servico,
		Instancia: b.Cfg.Instancia,
		Log:       b.Log,
		Relogio:   b.Relogio,
	}

	// Criar produtor (para publicar estado e anomalias).
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()

	// Ligar o produtor.
	ligacao, cancelar := context.WithTimeout(ctx, 10*time.Second)
	err = prod.Ligar(ligacao)
	cancelar()
	if err != nil {
		return err
	}

	// Verificar se em modo reconstrução.
	reconstruir := os.Getenv("RECONSTRUIR") == "true"
	if reconstruir {
		// Verificar confirmação de segurança.
		if os.Getenv("CONFIRMAR_RECONSTRUCAO") != "sim" {
			b.Log.Error("reconstrução recusada: CONFIRMAR_RECONSTRUCAO != 'sim'")
			return nil
		}
		b.Log.Info("RECONSTRUIR=true, CONFIRMAR_RECONSTRUCAO=sim: iniciando reconstrução")

		// Criar aplicador em modo reconstrução (sem publicação).
		aplicador := NovoAplicadorReconstrucao(prod, b.Log, b.Metricas, b.Relogio)

		// Executar reconstrução.
		if err := Reconstrucao(ctx, aplicador, b.Log); err != nil {
			b.Log.Error("reconstrução falhou", "erro", err)
			return err
		}
		b.Log.Info("reconstrução completada")
		return nil
	}

	// Modo normal: criar aplicador e executar.
	aplicador := NovoAplicador(prod, b.Log, b.Metricas, b.Relogio)

	// Executar aplicador (aguarda até cancelamento do contexto).
	go func() {
		if err := aplicador.Executar(ctx); err != nil {
			b.Log.Error("aplicador parou", "erro", err)
		}
	}()

	b.MarcarPronto()

	// Aguardar cancelamento.
	<-ctx.Done()

	b.Log.Info("C2 parando")
	return nil
}

// ServicosRequeridos lista os serviços que o C2 espera estar disponíveis.
var ServicosRequeridos = []string{
	"Kafka",
	"MySQL (C9)",
}

// ImplantacaoLocal mostra como correr localmente para testes.
// docker-compose -f compose.yaml --profile teste up c2-estado-virtual
// docker-compose logs c2-estado-virtual -f
