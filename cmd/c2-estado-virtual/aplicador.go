package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// AcessoDados é o que o C2 precisa do C9. O acessobd.Cliente cumpre-o; os testes usam um falso.
type AcessoDados interface {
	Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
}

// Publicador publica mensagens no Kafka. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// Aplicador aplica os eventos validados ao estado: decide, grava no C9 numa transação e publica em estado.
// O C2 é o único escritor do estado (CQRS).
type Aplicador struct {
	bd  AcessoDados
	pub Publicador
	top *Topologia
	mem *Memoria
	rel relogio.Relogio
	log *slog.Logger

	latencia   *metricas.Latencia // recebido_em (C1) → estado publicado
	latenciaC9 *metricas.Latencia // ida e volta de estado.registar_transicao
	aplicados  *metricas.Contador // eventos que mudaram o espaço ou o parque
	semMudanca *metricas.Contador // gravados sem mudar nada (heartbeat, ou recusados com anomalia)
	duplicados *metricas.Contador
	conflitos  *metricas.Contador

	// semPublicar fica ligado durante a reconstrução, para não repetir efeitos a jusante.
	semPublicar bool

	// limiares: tipos de fonte vigiados (LIMIARES_SYNC). Definidos pelo NovoVigilante, antes de Arrancar.
	limiares map[mensagens.TipoFonte]LimiarFonte

	// mu serializa a aplicação de eventos, a vigilância e as mudanças do parque: a vigilância não pode gravar
	// DESATUALIZADO depois de um evento ter acabado de repor SINCRONIZADO.
	mu sync.Mutex
}

// NovoAplicador liga as peças.
func NovoAplicador(bd AcessoDados, pub Publicador, top *Topologia, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo) *Aplicador {
	return &Aplicador{
		bd: bd, pub: pub, top: top, mem: NovaMemoria(), rel: rel, log: log,
		latencia:   reg.Latencia("latencia_evento_estado"),
		latenciaC9: reg.Latencia("latencia_c9"),
		aplicados:  reg.Contador("aplicados"),
		semMudanca: reg.Contador("sem_mudanca"),
		duplicados: reg.Contador("duplicados_bd"),
		conflitos:  reg.Contador("conflitos"),
	}
}

// Arrancar prepara o parque no C9, carrega o estado atual e publica-o todo. A publicação inicial cobre o caso
// "gravou mas não chegou a publicar" antes de uma queda (os consumidores são idempotentes).
func (a *Aplicador) Arrancar(ctx context.Context) error {
	if err := a.iniciarParque(ctx); err != nil {
		return err
	}
	if err := a.recarregar(ctx); err != nil {
		return err
	}
	return a.PublicarTudo(ctx)
}

// iniciarParque cria o parque no C9 ou atualiza a capacidade, sem mexer na ocupação.
func (a *Aplicador) iniciarParque(ctx context.Context) error {
	p, ok := a.top.Parque()
	if !ok {
		return errors.New("a topologia não tem PARQUE: o C3 tem de publicar a topologia antes de o C2 arrancar")
	}
	var parque mensagens.EstadoParqueMsg
	if err := a.bd.Executar(ctx, "estado.iniciar_parque", chaveParque(p.ParqueID),
		acessobd.IniciarParqueParams{ParqueID: p.ParqueID, Capacidade: p.CapacidadeViaturas}, &parque); err != nil {
		return fmt.Errorf("iniciar parque %s: %w", p.ParqueID, err)
	}
	a.mem.mudarCapacidade(parque)
	return nil
}

// recarregar lê do C9 o estado de todos os espaços, a sincronização das fontes e o parque.
func (a *Aplicador) recarregar(ctx context.Context) error {
	p, ok := a.top.Parque()
	if !ok {
		return errors.New("a topologia não tem PARQUE")
	}
	var espacos []mensagens.EstadoEspacoMsg
	if err := a.bd.Executar(ctx, "estado.obter_espacos", chaveProjecao, struct{}{}, &espacos); err != nil {
		return fmt.Errorf("obter espaços: %w", err)
	}
	var sinc []acessobd.Sincronizacao
	if err := a.bd.Executar(ctx, "estado.obter_sincronizacao", chaveProjecao, struct{}{}, &sinc); err != nil {
		return fmt.Errorf("obter sincronização: %w", err)
	}
	var parque mensagens.EstadoParqueMsg
	if err := a.bd.Executar(ctx, "estado.obter_parque", chaveParque(p.ParqueID), acessobd.ParqueParams{ParqueID: p.ParqueID}, &parque); err != nil {
		return fmt.Errorf("obter parque: %w", err)
	}
	agora := a.rel.Agora()
	a.mem.carregar(espacos, sinc, parque, agora)
	a.mem.semear(a.fontesVigiadas(), agora)
	return nil
}

// fontesVigiadas são as fontes ativas da topologia, com espaço, de um tipo com limiares.
func (a *Aplicador) fontesVigiadas() []mensagens.Fonte {
	var out []mensagens.Fonte
	for _, f := range a.top.Fontes() {
		if _, vigiada := a.limiares[f.TipoFonte]; vigiada && f.Ativa && f.EspacoID != "" {
			out = append(out, f)
		}
	}
	return out
}

// Posicoes devolve, por partição de eventos-validados, a última posição já gravada no C9 (para ComPosicoes).
// A posição fica na mesma transação que o efeito do evento, por isso o C2 consome sem grupo.
func (a *Aplicador) Posicoes(ctx context.Context) (map[string]map[int32]int64, error) {
	pos := map[int32]int64{}
	if err := a.bd.Executar(ctx, "estado.obter_posicoes", chaveProjecao,
		acessobd.TopicoParams{Topico: mensagens.TopicoEventosValidados}, &pos); err != nil {
		return nil, fmt.Errorf("obter posições: %w", err)
	}
	return map[string]map[int32]int64{mensagens.TopicoEventosValidados: pos}, nil
}

// MudouParque leva ao C9 uma alteração da capacidade do parque vinda da topologia e publica o parque.
func (a *Aplicador) MudouParque(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.iniciarParque(ctx); err != nil {
		return err
	}
	return a.publicarParque(ctx)
}

// Tratar é o tratador do consumidor de eventos-validados.
func (a *Aplicador) Tratar(ctx context.Context, m kafka.Mensagem) error {
	var ev mensagens.EventoValidado
	if err := mensagens.Desembrulhar(m.Envelope, mensagens.TipoEventoValidado, &ev); err != nil {
		return fmt.Errorf("%w: evento ilegível em %s/%d@%d: %v", kafka.ErrDescartar, m.Topico, m.Particao, m.Posicao, err)
	}
	return a.Aplicar(ctx, ev, m.Topico, m.Particao, m.Posicao)
}

// Aplicar decide, grava e publica um evento. Devolve erro só quando vale a pena repetir (C9 sem resposta ou
// publicação falhada); o consumidor repete com atraso crescente, sem avançar, e a ordem mantém-se.
func (a *Aplicador) Aplicar(ctx context.Context, ev mensagens.EventoValidado, topico string, particao int32, posicao int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	log := a.log.With("evento_id", ev.EventoID, "espaco_id", ev.EspacoID, "fonte_id", ev.FonteID)
	for tentativa := 1; ; tentativa++ {
		atual, parque := a.mem.atual(ev.EspacoID)
		dec := a.decidir(ev, atual, parque)

		params := acessobd.TransicaoParams{
			Evento: ev, Topico: topico, Particao: particao, Posicao: posicao,
			Aplicado: dec.Aplicado, EstadoNovo: dec.EstadoNovo, UltimoEventoIDEsperado: atual.UltimoEventoID,
		}
		if dec.Aplicado && dec.DeltaParque != 0 {
			params.Parque = &acessobd.DeltaParque{ParqueID: parque.ID, Delta: dec.DeltaParque}
		}
		antesC9 := a.rel.Agora()
		err := a.bd.Executar(ctx, "estado.registar_transicao", ev.EspacoID, params, nil)
		a.latenciaC9.Observar(a.rel.Agora().Sub(antesC9))

		switch {
		case err == nil:
			mudouEspaco := a.mem.aplicar(ev, dec)
			if mudouEspaco || (dec.Aplicado && dec.DeltaParque != 0) {
				a.aplicados.Inc()
			} else {
				a.semMudanca.Inc()
			}
			return a.depoisDeGravar(ctx, ev, dec, mudouEspaco)

		case errors.Is(err, acessobd.ErrDuplicado):
			// Já estava aplicado: nada muda, mas republica-se, caso a publicação anterior se tenha perdido.
			a.duplicados.Inc()
			log.Info("evento já registado no C9; a republicar o estado")
			if err := a.publicarEspaco(ctx, ev.EspacoID); err != nil {
				return err
			}
			return a.publicarParque(ctx)

		case errors.Is(err, acessobd.ErrConflito) && tentativa == 1:
			// A memória estava atrasada em relação ao C9 (ou o parque encheu): recarrega e decide de novo.
			a.conflitos.Inc()
			log.Warn("conflito no C9; a recarregar o estado e a decidir de novo")
			if err := a.recarregar(ctx); err != nil {
				return err
			}

		case errors.Is(err, acessobd.ErrConflito):
			a.conflitos.Inc()
			log.Error("conflito repetido no C9; evento não aplicado")
			return a.publicarAnomalia(ctx, ev, mensagens.MotivoTransicaoInvalida, "conflito repetido ao gravar a transição no C9")

		case errors.Is(err, acessobd.ErrInvalido):
			log.Error("o C9 recusou a transição como inválida; evento saltado", "erro", err)
			return fmt.Errorf("%w: %v", kafka.ErrDescartar, err)

		default:
			return fmt.Errorf("registar transição de %s: %w", ev.EventoID, err)
		}
	}
}

func (a *Aplicador) decidir(ev mensagens.EventoValidado, atual EstadoAtual, parque Parque) Decisao {
	tipo, ok := a.top.TipoEspaco(ev.EspacoID)
	if !ok {
		motivo := mensagens.MotivoTransicaoInvalida
		return Decisao{Anomalia: &motivo, Detalhe: "espaço " + ev.EspacoID + " não está na topologia"}
	}
	return Decidir(tipo, atual, parque, ev)
}

// depoisDeGravar publica o que mudou e a anomalia, se houver.
func (a *Aplicador) depoisDeGravar(ctx context.Context, ev mensagens.EventoValidado, dec Decisao, mudouEspaco bool) error {
	if mudouEspaco {
		if err := a.publicarEspaco(ctx, ev.EspacoID); err != nil {
			return err
		}
	}
	if dec.Aplicado && dec.DeltaParque != 0 {
		if err := a.publicarParque(ctx); err != nil {
			return err
		}
	}
	if dec.Anomalia != nil {
		if err := a.publicarAnomalia(ctx, ev, *dec.Anomalia, dec.Detalhe); err != nil {
			return err
		}
	}
	if dec.Aplicado && !a.semPublicar {
		a.latencia.Observar(a.rel.Agora().Sub(ev.RecebidoEm))
	}
	return nil
}

// PublicarTudo publica o estado de todos os espaços da topologia e do parque.
func (a *Aplicador) PublicarTudo(ctx context.Context) error {
	for _, id := range a.top.Espacos() {
		if err := a.publicarEspaco(ctx, id); err != nil {
			return err
		}
	}
	return a.publicarParque(ctx)
}

func (a *Aplicador) publicarEspaco(ctx context.Context, espacoID string) error {
	if a.semPublicar {
		return nil
	}
	msg := a.mem.mensagemEspaco(espacoID, a.rel.Agora())
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoEstado, espacoID, mensagens.TipoEstadoEspaco, msg); err != nil {
		return fmt.Errorf("publicar estado de %s: %w", espacoID, err)
	}
	return nil
}

func (a *Aplicador) publicarParque(ctx context.Context) error {
	if a.semPublicar {
		return nil
	}
	msg := a.mem.mensagemParque(a.rel.Agora())
	if msg.ParqueID == "" {
		return nil
	}
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoEstado, chaveParque(msg.ParqueID), mensagens.TipoEstadoParque, msg); err != nil {
		return fmt.Errorf("publicar parque %s: %w", msg.ParqueID, err)
	}
	return nil
}

func (a *Aplicador) publicarAnomalia(ctx context.Context, ev mensagens.EventoValidado, motivo mensagens.MotivoAnomalia, detalhe string) error {
	if a.semPublicar {
		return nil
	}
	agora := a.rel.Agora()
	original, _ := json.Marshal(ev)
	eventoID, fonteID, espacoID := ev.EventoID, ev.FonteID, ev.EspacoID
	anom := mensagens.Anomalia{
		AnomaliaID: mensagens.NovoID(agora), Motivo: motivo, Detalhe: detalhe, Origem: "c2-estado-virtual",
		EventoID: &eventoID, FonteID: &fonteID, EspacoID: &espacoID, PayloadOriginal: original, DetetadoEm: agora,
	}
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoAnomalias, ev.FonteID, mensagens.TipoAnomalia, anom); err != nil {
		return fmt.Errorf("publicar anomalia %s: %w", motivo, err)
	}
	return nil
}

func chaveParque(parqueID string) string { return "PARQUE:" + parqueID }

// chaveProjecao ordena as operações que leem ou limpam a projeção inteira (o C9 exige sempre uma chave).
const chaveProjecao = "PROJECAO"
