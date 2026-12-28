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

// prazoReconstrucao limita a releitura de eventos-validados desde o início.
const prazoReconstrucao = 30 * time.Minute

// Reconstruir apaga a projeção no C9 e volta a aplicar todos os eventos-validados, sem publicar; no fim publica o
// estado completo uma vez. Devolve as posições lidas, para o modo normal continuar a partir daí.
func Reconstruir(ctx context.Context, a *Aplicador, kcfg kafka.Config, log *slog.Logger) (map[string]map[int32]int64, error) {
	inicio := a.rel.Agora()
	var limpeza acessobd.LimpezaResultado
	if err := a.bd.Executar(ctx, "estado.limpar_projecao", chaveProjecao, acessobd.LimparProjecaoParams{Confirmacao: "APAGAR"}, &limpeza); err != nil {
		return nil, fmt.Errorf("limpar projeção: %w", err)
	}
	log.Info("projeção do estado apagada; a reconstruir", "linhas_apagadas", limpeza.Apagados)

	a.semPublicar = true
	if err := a.Arrancar(ctx); err != nil {
		return nil, err
	}
	lidos := 0
	carga, cancelar := context.WithTimeout(ctx, prazoReconstrucao)
	defer cancelar()
	posicoes, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoEventosValidados}, func(m kafka.Mensagem) error {
		lidos++
		if err := a.Tratar(carga, m); err != nil && !errors.Is(err, kafka.ErrDescartar) {
			return err
		}
		return nil
	})
	a.semPublicar = false
	if err != nil {
		return nil, fmt.Errorf("reler eventos-validados: %w", err)
	}
	if err := a.PublicarTudo(ctx); err != nil {
		return nil, err
	}
	log.Info("reconstrução concluída", "eventos_relidos", lidos, "duracao", a.rel.Agora().Sub(inicio).String(),
		"ocupados", a.mem.mensagemParque(a.rel.Agora()).Ocupados)
	return posicoes, nil
}
