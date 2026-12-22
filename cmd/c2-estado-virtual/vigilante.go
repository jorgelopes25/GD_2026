package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// LimiarFonte define os limiares de desatualização e indisponibilidade para um tipo de fonte.
type LimiarFonte struct {
	Desatualizado time.Duration
	Indisponivel  time.Duration
}

// Vigilante monitora a sincronização das fontes de dados.
type Vigilante struct {
	produtor       *kafka.Produtor
	log            *slog.Logger
	reg            *metricas.Registo
	rel            relogio.Relogio
	topologia      *Topologia
	cache          *Cache

	mu              sync.Mutex
	ultimoEvento    map[string]time.Time
	ultimoSyncStatus map[string]mensagens.SyncStatus

	limiares        map[string]LimiarFonte
	periodoBuscador time.Duration
	fontesPorEspaco map[string][]string
}

// NovoVigilante cria um novo vigilante de sincronização.
func NovoVigilante(produtor *kafka.Produtor, log *slog.Logger, reg *metricas.Registo, rel relogio.Relogio, topologia *Topologia, cache *Cache) *Vigilante {
	return &Vigilante{
		produtor:          produtor,
		log:               log,
		reg:               reg,
		rel:               rel,
		topologia:         topologia,
		cache:             cache,
		ultimoEvento:      make(map[string]time.Time),
		ultimoSyncStatus: make(map[string]mensagens.SyncStatus),
		limiares:          parseConfigLimiares(),
		periodoBuscador:   config.Duracao("PERIODO_VIGILANCIA", 10*time.Second),
	}
}

// parseConfigLimiares faz parse da variável LIMIARES_SYNC.
// Formato: TIPO=desatualizado/indisponivel separados por vírgula
// Ex: SENSOR_VAGA=90s/300s,GPS=120s/600s
func parseConfigLimiares() map[string]LimiarFonte {
	limiares := make(map[string]LimiarFonte)
	config := config.Texto("LIMIARES_SYNC", "")
	if config == "" {
		return limiares
	}

	for _, item := range strings.Split(config, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		partes := strings.Split(item, "=")
		if len(partes) != 2 {
			continue
		}
		tipoFonte := strings.TrimSpace(partes[0])
		tempos := strings.Split(strings.TrimSpace(partes[1]), "/")
		if len(tempos) != 2 {
			continue
		}
		desat, err1 := time.ParseDuration(strings.TrimSpace(tempos[0]))
		indisp, err2 := time.ParseDuration(strings.TrimSpace(tempos[1]))
		if err1 == nil && err2 == nil && desat > 0 && indisp > desat {
			limiares[tipoFonte] = LimiarFonte{
				Desatualizado: desat,
				Indisponivel:  indisp,
			}
		}
	}
	return limiares
}

// CarregarSincronizacao carrega o estado de sincronização do banco de dados (via C9).
func (v *Vigilante) CarregarSincronizacao(sincronizacoes []acessobd.Sincronizacao) {
	v.mu.Lock()
	defer v.mu.Unlock()

	for _, s := range sincronizacoes {
		chave := s.FonteID + ":" + s.EspacoID
		if s.UltimoEventoEm != nil {
			v.ultimoEvento[chave] = *s.UltimoEventoEm
		} else {
			v.ultimoEvento[chave] = v.rel.Agora()
		}
		v.ultimoSyncStatus[chave] = s.SyncStatus
	}
}

// AtualizarUltimoEvento atualiza o timestamp do último evento de uma fonte.
func (v *Vigilante) AtualizarUltimoEvento(fonteID, espacoID string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	chave := fonteID + ":" + espacoID
	v.ultimoEvento[chave] = v.rel.Agora()
	v.ultimoSyncStatus[chave] = mensagens.SincSincronizado
}

// Classificar é a função pura que determina o status de sincronização.
func Classificar(agora, ultimo time.Time, desat, indisp time.Duration) mensagens.SyncStatus {
	decorrido := agora.Sub(ultimo)
	if decorrido >= indisp {
		return mensagens.SincIndisponivel
	}
	if decorrido >= desat {
		return mensagens.SincDesatualizado
	}
	return mensagens.SincSincronizado
}

// Executar inicia o vigilante (ciclo de verificação periódico).
func (v *Vigilante) Executar(ctx context.Context) error {
	v.log.Info("vigilante de sincronização iniciado", "periodo", v.periodoBuscador)

	ticker := time.NewTicker(v.periodoBuscador)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			v.log.Info("vigilante de sincronização parando")
			return ctx.Err()
		case <-ticker.C:
			v.verificarSincronizacao(ctx)
		}
	}
}

// verificarSincronizacao verifica o estado de cada fonte vigiada.
func (v *Vigilante) verificarSincronizacao(ctx context.Context) {
	agora := v.rel.Agora()

	v.mu.Lock()
	fontes := make(map[string]time.Time)
	ultimosStatus := make(map[string]mensagens.SyncStatus)
	for chave, ultimo := range v.ultimoEvento {
		fontes[chave] = ultimo
		ultimosStatus[chave] = v.ultimoSyncStatus[chave]
	}
	v.mu.Unlock()

	for chaveCompleta, ultimoEvento := range fontes {
		partes := strings.Split(chaveCompleta, ":")
		if len(partes) != 2 {
			continue
		}
		fonteID := partes[0]
		espacoID := partes[1]

		tipoFonte := v.topologia.ObterTipoFonte(fonteID)
		if tipoFonte == "" {
			continue
		}

		limiar, monitorizada := v.limiares[string(tipoFonte)]
		if !monitorizada {
			continue
		}

		novoStatus := Classificar(agora, ultimoEvento, limiar.Desatualizado, limiar.Indisponivel)
		ultimoStatus := ultimosStatus[chaveCompleta]

		if novoStatus != ultimoStatus {
			v.publicarMudancaSincronizacao(ctx, fonteID, espacoID, novoStatus, ultimoStatus, agora)
		}
	}
}

// publicarMudancaSincronizacao publica uma mudança no estado de sincronização.
func (v *Vigilante) publicarMudancaSincronizacao(ctx context.Context, fonteID, espacoID string, novoStatus, ultimoStatus mensagens.SyncStatus, agora time.Time) {
	chaveCompleta := fonteID + ":" + espacoID

	v.log.Info("mudança de sincronização", "fonte_id", fonteID, "espaco_id", espacoID, "de", ultimoStatus, "para", novoStatus)

	v.mu.Lock()
	v.ultimoSyncStatus[chaveCompleta] = novoStatus
	v.mu.Unlock()

	estadoAtual, existe := v.cache.ObterEspaco(espacoID)
	if !existe {
		return
	}

	msg := mensagens.EstadoEspacoMsg{
		EspacoID:       espacoID,
		Estado:         estadoAtual.Estado,
		SyncStatus:     novoStatus,
		UltimoEventoID: estadoAtual.UltimoEventoID,
		AlteradoEm:     agora,
	}

	_, err := v.produtor.Publicar(ctx, "estado", espacoID, "estado_espaco", msg)
	if err != nil {
		v.log.Error("não conseguiu publicar estado do espaço", "espaco_id", espacoID, "erro", err)
	}

	if ultimoStatus == mensagens.SincSincronizado && novoStatus == mensagens.SincIndisponivel {
		v.publicarAnomaliaNaoDisponivel(ctx, fonteID, espacoID, agora)
	}
}

// publicarAnomaliaNaoDisponivel publica uma anomalia de fonte indisponível.
func (v *Vigilante) publicarAnomaliaNaoDisponivel(ctx context.Context, fonteID, espacoID string, agora time.Time) {
	v.log.Info("publicar anomalia FONTE_INDISPONIVEL", "fonte_id", fonteID, "espaco_id", espacoID)

	anom := mensagens.Anomalia{
		AnomaliaID: mensagens.NovoID(agora),
		Motivo:     mensagens.MotivoFonteIndisponivel,
		FonteID:    &fonteID,
		EspacoID:   &espacoID,
		DetetadoEm: agora,
	}

	_, err := v.produtor.Publicar(ctx, "anomalias", fonteID, "anomalia", anom)
	if err != nil {
		v.log.Error("não conseguiu publicar anomalia", "fonte_id", fonteID, "erro", err)
	}
}
