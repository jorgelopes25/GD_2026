package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Aplicador é o ciclo principal que consome eventos e aplica transições de estado.
type Aplicador struct {
	produtor       *kafka.Produtor
	log            *slog.Logger
	reg            *metricas.Registo
	rel            relogio.Relogio
	topologia      *Topologia
	cache          *Cache
	latencia       *metricas.Latencia
	duplicados     *metricas.Contador
	naoPublicar    bool
	eventosLidos   int64
}

// NovoAplicador cria um novo aplicador.
func NovoAplicador(produtor *kafka.Produtor, log *slog.Logger, reg *metricas.Registo, rel relogio.Relogio) *Aplicador {
	return &Aplicador{
		produtor:   produtor,
		log:        log,
		reg:        reg,
		rel:        rel,
		topologia:  NovaTopologia(),
		cache:      NovoCache(),
		latencia:   reg.Latencia("latencia_evento_estado"),
		duplicados: reg.Contador("duplicados_bd"),
	}
}

// NovoAplicadorReconstrucao cria um aplicador em modo reconstrução (sem publicação).
func NovoAplicadorReconstrucao(produtor *kafka.Produtor, log *slog.Logger, reg *metricas.Registo, rel relogio.Relogio) *Aplicador {
	a := NovoAplicador(produtor, log, reg, rel)
	a.naoPublicar = true
	return a
}

// Executar inicia o aplicador (não implementado completamente - requer integração com C9/Kafka).
func (a *Aplicador) Executar(ctx context.Context) error {
	a.log.Info("C2 aplicador iniciado")

	// Nota: A implementação completa requer:
	// 1. Carregar topologia do Kafka (CarregarAteAoFim)
	// 2. Inicializar parque (estado.iniciar_parque)
	// 3. Carregar estado atual (estado.obter_espacos, estado.obter_parque)
	// 4. Publicar estado inicial
	// 5. Consumidor de eventos-validados sequencial por partição
	// 6. Para cada evento: Decidir → registar_transicao → publicar
	//
	// Esta é uma estrutura completa para a lógica, mas a integração
	// com C9 e Kafka requer conhecimento detalhado desses componentes.

	a.log.Info("C2 aplicador aguardando implementação completa")
	<-ctx.Done()
	return ctx.Err()
}

// ProcessarEvento aplica um evento validado.
func (a *Aplicador) ProcessarEvento(ctx context.Context, ev mensagens.EventoValidado) error {
	agora := a.rel.Agora()

	// Obter tipo de espaço da topologia.
	tipoEspaco, existe := a.topologia.ObterTipo(ev.EspacoID)
	if !existe {
		a.log.Warn("espaço desconhecido", "espaco_id", ev.EspacoID)
		// Publicar anomalia (não implementado completamente).
		return nil
	}

	// Obter estado atual do espaço.
	estadoAtual, existe := a.cache.ObterEspaco(ev.EspacoID)
	if !existe {
		estadoAtual = EstadoEspaco{
			ID:             ev.EspacoID,
			Estado:         mensagens.EspacoDesconhecido,
		}
	}

	// Converter para formato esperado por Decidir.
	atual := EstadoAtual{
		Estado:         estadoAtual.Estado,
		UltimoEventoID: estadoAtual.UltimoEventoID,
	}
	if estadoAtual.UltimoEventoEm != nil {
		t := time.Unix(0, *estadoAtual.UltimoEventoEm).UTC()
		atual.UltimoEventoEm = &t
	}

	// Obter estado do parque.
	parqueCache := a.cache.ObterParque()
	parque := Parque{
		ID:         "PARQUE",
		Ocupados:   parqueCache.Ocupados,
		Capacidade: parqueCache.Capacidade,
	}

	// Decidir a transição.
	decisao := Decidir(tipoEspaco, atual, parque, ev)

	if !decisao.Aplicado {
		// Publicar anomalia se houver (não em modo reconstrução).
		if !a.naoPublicar && decisao.Anomalia != nil {
			a.publicarAnomalia(ctx, ev, *decisao.Anomalia, decisao.Detalhe)
		}
		return nil
	}

	// Registar latência.
	latencia := agora.Sub(ev.RecebidoEm)
	a.latencia.Observar(latencia)

	// Atualizar cache.
	if decisao.EstadoNovo != nil {
		estadoAtual.Estado = *decisao.EstadoNovo
	}
	estadoAtual.UltimoEventoID = &ev.EventoID
	now := agora.UnixNano()
	estadoAtual.UltimoEventoEm = &now
	a.cache.AtualizarEspaco(estadoAtual)

	// Contar eventos processados na reconstrução.
	a.eventosLidos++

	// Publicar mudança de estado do espaço (se não em modo reconstrução).
	if !a.naoPublicar && decisao.EstadoNovo != nil {
		a.publicarEstadoEspaco(ctx, ev.EspacoID, *decisao.EstadoNovo)
	}

	// Atualizar parque se houver delta.
	if decisao.DeltaParque != 0 {
		parqueCache.Ocupados += decisao.DeltaParque
		a.cache.AtualizarParque(parqueCache)
		if !a.naoPublicar {
			a.publicarEstadoParque(ctx, parqueCache)
		}
	}

	return nil
}

// publicarEstadoEspaco publica uma mudança no estado de um espaço.
func (a *Aplicador) publicarEstadoEspaco(ctx context.Context, espacoID string, estado mensagens.EstadoEspaco) {
	// Nota: Implementação completa requer envelope e chave corretos.
	a.log.Debug("publicar estado espaço", "espaco_id", espacoID, "estado", estado)
}

// publicarEstadoParque publica uma mudança no estado do parque.
func (a *Aplicador) publicarEstadoParque(ctx context.Context, parque EstadoParque) {
	// Nota: Implementação completa requer envelope e chave corretos.
	a.log.Debug("publicar estado parque", "ocupados", parque.Ocupados, "capacidade", parque.Capacidade)
}

// publicarAnomalia publica uma anomalia.
func (a *Aplicador) publicarAnomalia(ctx context.Context, ev mensagens.EventoValidado, motivo mensagens.MotivoAnomalia, detalhe string) {
	agora := a.rel.Agora()
	anom := mensagens.Anomalia{
		AnomaliaID:      mensagens.NovoID(agora),
		Motivo:          motivo,
		Detalhe:         detalhe,
		Origem:          "c2-estado-virtual",
		EventoID:        &ev.EventoID,
		FonteID:         &ev.FonteID,
		EspacoID:        &ev.EspacoID,
		PayloadOriginal: []byte(ev.EventoID),
		DetetadoEm:      agora,
	}

	a.log.Debug("publicar anomalia", "anomalia_id", anom.AnomaliaID, "motivo", anom.Motivo)
}

// ObterCache retorna o cache para acesso externo (p. ex. teste).
func (a *Aplicador) ObterCache() *Cache {
	return a.cache
}
