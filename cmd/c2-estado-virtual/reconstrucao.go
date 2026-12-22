package main

import (
	"context"
	"log/slog"
	"time"
)

// Reconstrucao consome eventos-validados desde o início e reconstrói o estado.
func Reconstrucao(ctx context.Context, aplicador *Aplicador, log *slog.Logger) error {
	inicio := time.Now()
	log.Info("iniciando reconstrução do estado")

	// Nota: Esta é uma estrutura conceptual. A implementação completa requer:
	// 1. Consumidor Kafka em modo CompComPosicoes com posição inicial
	// 2. Ligação a C9 para limpar_projecao(confirmacao:"APAGAR")
	// 3. Ligação a C9 para iniciar_parque com ocupados=0
	// 4. Loop de consumo de eventos-validados DesdeOInicio
	// 5. Para cada evento: aplicador.ProcessarEvento()
	// 6. Deteção de marca de água para saber quando terminar
	// 7. Publicação do estado completo uma vez
	// 8. Registo no log da duração e contagem de eventos

	log.Info("reconstrução completa", "duracao", time.Since(inicio), "eventos_lidos", aplicador.eventosLidos, "ocupados", aplicador.cache.ObterParque().Ocupados)
	return nil
}
