package main

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// maxExecucoes é o número de simulações a correr ao mesmo tempo; as outras esperam em EM_EXECUCAO.
const maxExecucoes = 2

// prazoGravar limita a gravação do resultado e a publicação.
const prazoGravar = 15 * time.Second

// Executor corre os cenários em segundo plano, grava o resultado e publica-o em simulacao-resultados.
type Executor struct {
	repo Repositorio
	pub  Publicador
	rel  relogio.Relogio
	log  *slog.Logger

	vagas chan struct{}
	grupo sync.WaitGroup

	concluidas, falhadas *metricas.Contador
	duracao              *metricas.Latencia
}

// NovoExecutor liga as peças.
func NovoExecutor(repo Repositorio, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo) *Executor {
	return &Executor{repo: repo, pub: pub, rel: rel, log: log.With("parte", "execucao"), vagas: make(chan struct{}, maxExecucoes),
		concluidas: reg.Contador("simulacoes_concluidas"), falhadas: reg.Contador("simulacoes_falhadas"),
		duracao: reg.Latencia("duracao_simulacao")}
}

// Lancar corre o cenário numa goroutine. O cenário já tem de estar EM_EXECUCAO. ctx é o do serviço, não o do comando:
// a simulação continua depois de o Gestor receber a resposta.
func (e *Executor) Lancar(ctx context.Context, c Cenario) {
	e.grupo.Add(1)
	go func() {
		defer e.grupo.Done()
		select {
		case e.vagas <- struct{}{}:
			defer func() { <-e.vagas }()
		case <-ctx.Done():
			return // fica EM_EXECUCAO; o arranque seguinte passa-o a FALHADO
		}
		if err := e.correr(ctx, c); err != nil {
			e.falhadas.Inc()
			e.log.Error("simulação falhou", "cenario_id", c.CenarioID, "erro", err)
			prazo, cancelar := context.WithTimeout(ctx, prazoGravar)
			defer cancelar()
			if err := e.repo.FalharExecucao(prazo, c.CenarioID); err != nil {
				e.log.Error("cenário por marcar como FALHADO", "cenario_id", c.CenarioID, "erro", err)
			}
		}
	}()
}

// Esperar espera pelas simulações em curso.
func (e *Executor) Esperar() { e.grupo.Wait() }

func (e *Executor) correr(ctx context.Context, c Cenario) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("o motor entrou em pânico: %v", p)
		}
	}()
	ref, err := e.repo.ObterReferencia(ctx, c.ReferenciaID)
	if err != nil {
		return fmt.Errorf("ler a referência %s: %w", c.ReferenciaID, err)
	}
	inicio := e.rel.Agora()
	met := Simular(ref.Fotografia, c.Parametros, c.Semente)
	fim := e.rel.Agora()
	e.duracao.Observar(fim.Sub(inicio))

	prazo, cancelar := context.WithTimeout(ctx, prazoGravar)
	defer cancelar()
	id, err := e.repo.ConcluirExecucao(prazo, c.CenarioID, ref.Posicoes, met, fim)
	if err != nil {
		return fmt.Errorf("gravar o resultado: %w", err)
	}
	e.concluidas.Inc()
	e.log.Info("simulação concluída", "cenario_id", c.CenarioID, "resultado_id", id, "duracao_ms", fim.Sub(inicio).Milliseconds())

	// O resultado já está gravado: daqui para a frente uma falha só atrasa o ecrã, que volta a ler com simulacao.listar.
	c.Resultado = &Resultado{ResultadoID: id, Metricas: met, ConcluidoEm: fim}
	outros, errLista := e.repo.ListarCenarios(prazo, c.ReferenciaID)
	if errLista != nil {
		e.log.Warn("resultado publicado sem comparação", "cenario_id", c.CenarioID, "erro", errLista)
	}
	r := mensagens.ResultadoSimulacao{CenarioID: c.CenarioID, ResultadoID: strconv.FormatInt(id, 10), Semente: c.Semente,
		Metricas: met, Comparacao: comparacaoDe(c, outros), ConcluidoEm: fim}
	if _, errPub := e.pub.Publicar(prazo, mensagens.TopicoSimulacaoResultados, c.CenarioID, mensagens.TipoResultadoSimulacao, r); errPub != nil {
		e.log.Error("resultado por publicar", "cenario_id", c.CenarioID, "erro", errPub)
	}
	return nil
}
