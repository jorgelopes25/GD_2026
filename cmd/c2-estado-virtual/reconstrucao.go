package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const (
	// prazoReconstrucao limita a releitura de eventos-validados desde o início.
	prazoReconstrucao = 30 * time.Minute
	// tentativasReconstrucao: quantas vezes um evento é repetido quando o C9 falha durante a reconstrução.
	tentativasReconstrucao = 6
	// esperaInicialReconstrucao: primeira espera entre tentativas; duplica a cada falha.
	esperaInicialReconstrucao = 200 * time.Millisecond
)

// errReconstrucaoNaoConfirmada: RECONSTRUIR=true sem CONFIRMAR_RECONSTRUCAO=sim.
var errReconstrucaoNaoConfirmada = errors.New("reconstrução recusada: RECONSTRUIR=true exige CONFIRMAR_RECONSTRUCAO=sim")

// confirmarReconstrucao protege a limpeza da projeção contra um arranque com a flag ligada por engano.
func confirmarReconstrucao(reconstruir bool, confirmacao string) error {
	if reconstruir && confirmacao != "sim" {
		return errReconstrucaoNaoConfirmada
	}
	return nil
}

// Carregador lê eventos-validados desde o início até às marcas de água do momento em que começa, chama f para
// cada mensagem e devolve as posições lidas. Em produção é kafka.CarregarAteAoFim; nos testes, uma lista.
type Carregador func(ctx context.Context, f func(kafka.Mensagem) error) (map[string]map[int32]int64, error)

// carregadorKafka lê eventos-validados do Kafka.
func carregadorKafka(kcfg kafka.Config) Carregador {
	return func(ctx context.Context, f func(kafka.Mensagem) error) (map[string]map[int32]int64, error) {
		return kafka.CarregarAteAoFim(ctx, kcfg, []string{mensagens.TopicoEventosValidados}, f)
	}
}

// ResumoReconstrucao é o que fica no log no fim de uma reconstrução.
type ResumoReconstrucao struct {
	EventosRelidos int
	Duracao        time.Duration
	Ocupados       int
}

// Reconstruir apaga a projeção no C9 e volta a aplicar todos os eventos-validados com o mesmo aplicador, sem
// publicar em estado nem em anomalias; no fim publica o estado completo uma vez. Devolve as posições lidas, para
// o modo normal continuar a partir daí.
func Reconstruir(ctx context.Context, a *Aplicador, carregar Carregador, log *slog.Logger) (map[string]map[int32]int64, ResumoReconstrucao, error) {
	var resumo ResumoReconstrucao
	inicio := a.rel.Agora()
	var limpeza acessobd.LimpezaResultado
	if err := a.bd.Executar(ctx, "estado.limpar_projecao", chaveProjecao, acessobd.LimparProjecaoParams{Confirmacao: "APAGAR"}, &limpeza); err != nil {
		return nil, resumo, fmt.Errorf("limpar projeção: %w", err)
	}
	log.Info("projeção do estado apagada; a reconstruir", "linhas_apagadas", limpeza.Apagados)

	a.semPublicar = true
	defer func() { a.semPublicar = false }()
	// Arrancar volta a criar o parque (ocupados=0, depois da limpeza) e lê a projeção vazia para a memória.
	if err := a.Arrancar(ctx); err != nil {
		return nil, resumo, err
	}
	carga, cancelar := context.WithTimeout(ctx, prazoReconstrucao)
	defer cancelar()
	posicoes, err := carregar(carga, func(m kafka.Mensagem) error {
		resumo.EventosRelidos++
		return tratarComRepeticao(carga, a, m, log)
	})
	if err != nil {
		return nil, resumo, fmt.Errorf("reler eventos-validados: %w", err)
	}
	a.semPublicar = false
	if err := a.PublicarTudo(ctx); err != nil {
		return nil, resumo, err
	}
	resumo.Duracao = a.rel.Agora().Sub(inicio)
	resumo.Ocupados = a.mem.mensagemParque(a.rel.Agora()).Ocupados
	log.Info("reconstrução concluída", "eventos_relidos", resumo.EventosRelidos,
		"duracao", resumo.Duracao.String(), "ocupados", resumo.Ocupados)
	return posicoes, resumo, nil
}

// tratarComRepeticao aplica uma mensagem; se o C9 falhar, repete com espera crescente em vez de abortar a
// reconstrução inteira. Mensagens ilegíveis são saltadas, como no modo normal.
func tratarComRepeticao(ctx context.Context, a *Aplicador, m kafka.Mensagem, log *slog.Logger) error {
	espera := esperaInicialReconstrucao
	for tentativa := 1; ; tentativa++ {
		err := a.Tratar(ctx, m)
		if err == nil || errors.Is(err, kafka.ErrDescartar) {
			return nil
		}
		if tentativa == tentativasReconstrucao {
			return fmt.Errorf("evento em %s/%d@%d: %w", m.Topico, m.Particao, m.Posicao, err)
		}
		log.Warn("falha ao reaplicar evento; a repetir", "posicao", m.Posicao, "tentativa", tentativa, "erro", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(espera):
		}
		espera *= 2
	}
}
