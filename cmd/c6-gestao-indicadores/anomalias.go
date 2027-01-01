package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
)

// grupoAnomalias: o registo precisa de ver cada anomalia uma vez a nível lógico (as reentregas são DUPLICADO).
const grupoAnomalias = "c6-anomalias"

// maxMotivo é o tamanho da coluna motivo (caracteres, não bytes).
const maxMotivo = 255

// AcessoDados é o que o C6 precisa do C9. O acessobd.Cliente cumpre-o; os testes usam um falso.
type AcessoDados interface {
	Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
}

// RegistoAnomalias grava no C9 cada anomalia publicada pelo C1 e pelo C2 (rastreabilidade, Tabela 16).
type RegistoAnomalias struct {
	bd  AcessoDados
	log *slog.Logger

	gravadas    *metricas.Contador
	repetidas   *metricas.Contador
	descartadas *metricas.Contador
}

// NovoRegistoAnomalias liga o registo ao C9.
func NovoRegistoAnomalias(bd AcessoDados, log *slog.Logger, reg *metricas.Registo) *RegistoAnomalias {
	return &RegistoAnomalias{
		bd: bd, log: log.With("parte", "anomalias"),
		gravadas:    reg.Contador("anomalias_gravadas"),
		repetidas:   reg.Contador("anomalias_repetidas"),
		descartadas: reg.Contador("anomalias_descartadas"),
	}
}

// Tratar é o tratador do consumidor de `anomalias`. Uma reentrega (DUPLICADO no C9) avança sem erro; uma mensagem
// ilegível ou que o C9 recusa é saltada; as outras falhas do C9 voltam ao consumidor, que repete.
func (r *RegistoAnomalias) Tratar(ctx context.Context, m kafka.Mensagem) error {
	var a mensagens.Anomalia
	if err := mensagens.Desembrulhar(m.Envelope, mensagens.TipoAnomalia, &a); err != nil {
		r.descartadas.Inc()
		return fmt.Errorf("%w: anomalia ilegível em %d@%d: %v", kafka.ErrDescartar, m.Particao, m.Posicao, err)
	}
	p := paraGravar(a)
	chave := p.AnomaliaUID
	if p.FonteID != nil {
		chave = *p.FonteID
	}
	err := r.bd.Executar(ctx, "indicadores.gravar_anomalia", chave, p, nil)
	switch {
	case err == nil:
		r.gravadas.Inc()
		return nil
	case errors.Is(err, acessobd.ErrDuplicado):
		r.repetidas.Inc()
		r.log.Debug("anomalia já registada (reentrega)", "anomalia_id", a.AnomaliaID)
		return nil
	case errors.Is(err, acessobd.ErrInvalido):
		r.descartadas.Inc()
		r.log.Error("o C9 recusou a anomalia; saltada", "anomalia_id", a.AnomaliaID, "erro", err)
		return fmt.Errorf("%w: %v", kafka.ErrDescartar, err)
	default:
		return fmt.Errorf("gravar anomalia %s: %w", a.AnomaliaID, err)
	}
}

// paraGravar passa a anomalia da mensagem para a linha de indicadores.anomalia_evento.
func paraGravar(a mensagens.Anomalia) acessobd.GravarAnomaliaParams {
	return acessobd.GravarAnomaliaParams{
		AnomaliaUID: a.AnomaliaID, EventoID: a.EventoID, FonteID: a.FonteID, EspacoID: a.EspacoID,
		Origem: a.Origem, PayloadOriginal: a.PayloadOriginal, Motivo: textoMotivo(a.Motivo, a.Detalhe),
		DetetadoEm: a.DetetadoEm,
	}
}

// textoMotivo é "<MOTIVO>: <detalhe>" (ou só "<MOTIVO>" sem detalhe), cortado a 255 caracteres sem partir UTF-8.
func textoMotivo(motivo mensagens.MotivoAnomalia, detalhe string) string {
	t := string(motivo)
	if d := strings.TrimSpace(detalhe); d != "" {
		t += ": " + d
	}
	if utf8.RuneCountInString(t) <= maxMotivo {
		return t
	}
	return string([]rune(t)[:maxMotivo])
}
