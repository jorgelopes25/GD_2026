package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// chaveBD é a chave de ordenação dos pedidos ao C9: todas as escritas do C4 vão pela mesma partição, por ordem
// (a escala tem de estar gravada antes da atribuição que a refere, e as decisões da T27 mexem em dois cais).
const chaveBD = "alocacao"

// decididoPorSistema é quem decide as atribuições automáticas.
const decididoPorSistema = "SISTEMA"

// Motivos das atribuições automáticas.
const (
	motivoPreferido    = "preferido"
	motivoMelhorAjuste = "melhor ajuste"
)

// AcessoDados é o que o C4 precisa do C9. O acessobd.Cliente cumpre-o; os testes usam um falso.
type AcessoDados interface {
	Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
}

// Publicador publica mensagens no Kafka. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// eventoPendente é um evento que ficou por publicar (a atribuição já está gravada no C9).
type eventoPendente struct {
	chave  string
	evento mensagens.EventoAlocacao
}

// Alocador corre o ciclo de atribuição: para cada chegada no horizonte sem atribuição, escolhe um cais, grava
// no C9 e publica em alocacoes.
type Alocador struct {
	mem       *Memoria
	bd        AcessoDados
	pub       Publicador
	rel       relogio.Relogio
	log       *slog.Logger
	horizonte time.Duration

	mu          sync.Mutex
	porPublicar []eventoPendente

	atribuicoes    *metricas.Contador
	semEspaco      *metricas.Contador
	falhasGravar   *metricas.Contador
	falhasPublicar *metricas.Contador
	duracao        *metricas.Latencia
}

// NovoAlocador liga as peças.
func NovoAlocador(mem *Memoria, bd AcessoDados, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo,
	horizonte time.Duration) *Alocador {
	return &Alocador{mem: mem, bd: bd, pub: pub, rel: rel, log: log.With("parte", "atribuicao"), horizonte: horizonte,
		atribuicoes: reg.Contador("atribuicoes_criadas"), semEspaco: reg.Contador("avisos_sem_espaco"),
		falhasGravar: reg.Contador("falhas_gravar_atribuicao"), falhasPublicar: reg.Contador("falhas_publicar_alocacao"),
		duracao: reg.Latencia("duracao_ciclo_alocacao")}
}

// Executar faz um ciclo logo e depois um a cada período, até o contexto terminar.
func (a *Alocador) Executar(ctx context.Context, periodo time.Duration) error {
	ticker := a.rel.NovoTicker(periodo)
	defer ticker.Parar()
	for {
		if err := a.Ciclo(ctx); err != nil && !errors.Is(err, context.Canceled) {
			a.log.Warn("ciclo de atribuição com falhas", "erro", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
		}
	}
}

// Ciclo trata as chegadas pendentes por ordem de chegada prevista e depois de servico_id. As atribuições feitas
// no próprio ciclo contam logo como reservas para as seguintes. Devolve o primeiro erro (o resto continua).
func (a *Alocador) Ciclo(ctx context.Context) error {
	inicio := a.rel.Agora()
	defer func() { a.duracao.Observar(a.rel.Agora().Sub(inicio)) }()
	var primeiro error
	guardar := func(err error) {
		if primeiro == nil {
			primeiro = err
		}
	}
	if err := a.republicar(ctx); err != nil {
		guardar(err)
	}

	f := a.mem.Fotografar(inicio, a.horizonte)
	reservas := f.Reservas
	for _, s := range f.Pendentes {
		p := alocacao.PedidoDe(s)
		espaco, ok := alocacao.Escolher(p, f.Espacos, reservas, f.Ocupados, inicio, nil)
		if !ok {
			if a.mem.MarcarSemEspaco(s.ServicoID) {
				a.semEspaco.Inc()
				ev := mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocSemEspaco, ServicoID: s.ServicoID,
					Descricao: descricaoSemEspaco(s), OcorridoEm: inicio}
				a.log.Warn("sem cais para o serviço", "servico", s.ServicoID, "chegada", s.ChegadaPrevista)
				if err := a.publicar(ctx, s.ServicoID, ev); err != nil {
					guardar(err)
				}
			}
			continue
		}
		motivo := motivoMelhorAjuste
		if espaco == p.Preferido {
			motivo = motivoPreferido
		}
		atr := mensagens.Atribuicao{AtribuicaoID: mensagens.NovoID(inicio), ServicoID: s.ServicoID, EspacoID: espaco,
			InicioPrevisto: s.ChegadaPrevista, FimPrevisto: s.PartidaPrevista, Estado: mensagens.AtribuicaoAtiva,
			Motivo: motivo, DecididoPor: decididoPorSistema, DecididoEm: inicio}
		if err := a.bd.Executar(ctx, "alocacao.gravar_atribuicao", chaveBD, atr, nil); err != nil {
			// Fica por atribuir; o próximo ciclo tenta de novo (com outro id).
			a.falhasGravar.Inc()
			guardar(fmt.Errorf("gravar atribuição de %s: %w", s.ServicoID, err))
			continue
		}
		a.mem.GuardarAtribuicao(atr)
		reservas = append(reservas, alocacao.ReservaDe(atr))
		a.atribuicoes.Inc()
		a.log.Info("cais atribuído", "servico", s.ServicoID, "espaco", espaco, "motivo", motivo, "chegada", s.ChegadaPrevista)
		ev := mensagens.EventoAlocacao{Tipo: mensagens.EventoAlocAtribuicao, Atribuicao: &atr, EspacoID: espaco,
			ServicoID: s.ServicoID, Descricao: fmt.Sprintf("%s → %s (%s)", s.ServicoID, espaco, motivo), OcorridoEm: inicio}
		if err := a.publicar(ctx, espaco, ev); err != nil {
			guardar(err)
		}
	}
	return primeiro
}

// publicar envia o evento; se falhar, fica na lista para o próximo ciclo (a decisão já está gravada no C9 e o
// painel tem de a ver).
func (a *Alocador) publicar(ctx context.Context, chave string, ev mensagens.EventoAlocacao) error {
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoAlocacoes, chave, mensagens.TipoEventoAlocacaoMsg, ev); err != nil {
		a.falhasPublicar.Inc()
		a.mu.Lock()
		a.porPublicar = append(a.porPublicar, eventoPendente{chave: chave, evento: ev})
		a.mu.Unlock()
		return fmt.Errorf("publicar %s de %s: %w", ev.Tipo, ev.ServicoID, err)
	}
	return nil
}

// republicar tenta de novo os eventos que falharam, pela ordem original. Para no primeiro que volta a falhar.
func (a *Alocador) republicar(ctx context.Context) error {
	a.mu.Lock()
	pendentes := a.porPublicar
	a.porPublicar = nil
	a.mu.Unlock()
	for i, p := range pendentes {
		if _, err := a.pub.Publicar(ctx, mensagens.TopicoAlocacoes, p.chave, mensagens.TipoEventoAlocacaoMsg, p.evento); err != nil {
			a.mu.Lock()
			a.porPublicar = append(pendentes[i:], a.porPublicar...)
			a.mu.Unlock()
			return fmt.Errorf("republicar %s de %s: %w", p.evento.Tipo, p.evento.ServicoID, err)
		}
	}
	return nil
}

func descricaoSemEspaco(s mensagens.Escala) string {
	return fmt.Sprintf("sem cais compatível e livre para %s (%s, %.1f m) com chegada às %s UTC",
		s.ServicoID, s.TipoViatura, s.ComprimentoM, s.ChegadaPrevista.UTC().Format("15:04"))
}

// tratarEscala grava a escala no C9 (upsert) e depois põe-na em memória. Uma escala inválida é descartada; uma
// falha do C9 é devolvida para o consumidor repetir (o grupo só avança depois de gravada).
func tratarEscala(ctx context.Context, bd AcessoDados, mem *Memoria, env mensagens.Envelope) error {
	var e mensagens.Escala
	if err := mensagens.Desembrulhar(env, mensagens.TipoEscala, &e); err != nil {
		return fmt.Errorf("%w: %v", kafka.ErrDescartar, err)
	}
	if err := e.Validar(); err != nil || !e.PartidaPrevista.After(e.ChegadaPrevista) {
		return fmt.Errorf("%w: escala de %q inválida", kafka.ErrDescartar, e.ServicoID)
	}
	if err := bd.Executar(ctx, "alocacao.gravar_escala", chaveBD, e, nil); err != nil {
		if errors.Is(err, acessobd.ErrInvalido) {
			return fmt.Errorf("%w: %v", kafka.ErrDescartar, err)
		}
		return err
	}
	return mem.AplicarEscala(e)
}
