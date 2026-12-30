package main

import (
	"context"
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
)

// PublicadorKafka é o que o publicador precisa do produtor. O kafka.Produtor real cumpre-a; os testes usam um falso.
type PublicadorKafka interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// Publicador é o filtro final. Ao contrário dos outros filtros, lê também o canal de anomalias, por isso não cabe
// na interface Filtro (que só o deixa escrever nele).
type Publicador struct {
	produtor PublicadorKafka
	log      *slog.Logger

	publicadosEventos   *metricas.Contador
	publicadasAnomalias *metricas.Contador
	falhasPublicacao    *metricas.Contador
	latencia            *metricas.Latencia // recebido_em → publicado em eventos-validados (inclui a janela de ordenação)
}

// novoPublicador liga o publicador ao produtor e aos contadores do serviço.
func novoPublicador(produtor PublicadorKafka, reg *metricas.Registo, log *slog.Logger) *Publicador {
	return &Publicador{
		produtor:            produtor,
		log:                 log,
		publicadosEventos:   reg.Contador("publicados_eventos"),
		publicadasAnomalias: reg.Contador("publicadas_anomalias"),
		falhasPublicacao:    reg.Contador("falhas_publicacao"),
		latencia:            reg.Latencia("latencia_rececao_publicacao"),
	}
}

// Processar publica até as duas entradas fecharem. Eventos vão para eventos-validados (chave espaco_id);
// anomalias para anomalias (chave fonte_id, ou espaco_id, ou "desconhecida").
func (p *Publicador) Processar(ctx context.Context, entrada <-chan Item, anomalias <-chan mensagens.Anomalia) {
	for entrada != nil || anomalias != nil {
		select {
		case <-ctx.Done():
			return
		case it, ok := <-entrada:
			if !ok {
				entrada = nil
				continue
			}
			p.publicarEvento(ctx, it)
		case a, ok := <-anomalias:
			if !ok {
				anomalias = nil
				continue
			}
			p.publicarAnomalia(ctx, a)
		}
	}
}

func (p *Publicador) publicarEvento(ctx context.Context, it Item) {
	if it.Evento == nil {
		return // o validador só deixa passar eventos preenchidos
	}
	env, err := p.produtor.Publicar(ctx, mensagens.TopicoEventosValidados, it.Evento.EspacoID,
		mensagens.TipoEventoValidado, it.Evento)
	if err != nil {
		p.falhasPublicacao.Inc()
		p.log.Error("evento não publicado", "evento_id", it.Evento.EventoID, "erro", err)
		return
	}
	p.publicadosEventos.Inc()
	if !env.CriadoEm.IsZero() {
		p.latencia.Observar(env.CriadoEm.Sub(it.Evento.RecebidoEm))
	}
}

func (p *Publicador) publicarAnomalia(ctx context.Context, a mensagens.Anomalia) {
	chave := "desconhecida"
	switch {
	case a.FonteID != nil:
		chave = *a.FonteID
	case a.EspacoID != nil:
		chave = *a.EspacoID
	}
	// Ponto único de saída das anomalias da cadeia: o conteúdo original vai sem o viatura_id (RNF05).
	a.PayloadOriginal = privacidade.LimparPayload(a.PayloadOriginal)
	if _, err := p.produtor.Publicar(ctx, mensagens.TopicoAnomalias, chave, mensagens.TipoAnomalia, a); err != nil {
		p.falhasPublicacao.Inc()
		p.log.Error("anomalia não publicada", "anomalia_id", a.AnomaliaID, "erro", err)
		return
	}
	p.publicadasAnomalias.Inc()
}
