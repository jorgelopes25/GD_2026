package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// loteConservacao é o máximo de linhas de cada tabela alteradas por pedido ao C9 (transações curtas).
const loteConservacao = 5000

// Conservacao apaga os identificadores de viatura e os ficheiros de exportação depois do prazo (T34, RNF05).
type Conservacao struct {
	bd      AcessoDados
	rel     relogio.Relogio
	log     *slog.Logger
	dir     string
	dias    int
	periodo time.Duration
}

// Executar aplica o prazo logo no arranque e depois a cada período. Sem a primeira vez, um serviço reiniciado todos
// os dias nunca apagava nada. Uma falha fica no log e tenta-se outra vez no período seguinte.
func (c *Conservacao) Executar(ctx context.Context) error {
	ticker := c.rel.NovoTicker(c.periodo)
	defer ticker.Parar()
	for {
		if err := c.aplicar(ctx); err != nil && ctx.Err() == nil {
			c.log.Error("conservação falhou; volta a tentar no próximo período", "erro", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C():
		}
	}
}

// aplicar faz uma passagem. Os ficheiros apagam-se mesmo que o C9 falhe.
func (c *Conservacao) aplicar(ctx context.Context) error {
	corte := c.rel.Agora().Add(-time.Duration(c.dias) * 24 * time.Hour)
	ficheiros, errFicheiros := c.apagarFicheiros(corte)
	var total acessobd.AnonimizarAntigosResultado
	var errBD error
	for {
		var r acessobd.AnonimizarAntigosResultado
		if errBD = c.bd.Executar(ctx, "exportacao.anonimizar_antigos", chaveBDExportacao,
			acessobd.AnonimizarAntigosParams{AntesDe: corte, Limite: loteConservacao}, &r); errBD != nil {
			errBD = fmt.Errorf("anonimizar antigos: %w", errBD)
			break
		}
		total.Eventos += r.Eventos
		total.Escalas += r.Escalas
		if !r.Restam {
			break
		}
	}
	c.log.Info("conservação aplicada", "dias", c.dias, "antes_de", corte, "eventos_anonimizados", total.Eventos,
		"escalas_anonimizadas", total.Escalas, "ficheiros_apagados", ficheiros)
	return errors.Join(errBD, errFicheiros)
}

// apagarFicheiros apaga as exportações anteriores ao corte. Só toca em ficheiros com nome de exportação e nos
// temporários que uma paragem a meio tenha deixado.
func (c *Conservacao) apagarFicheiros(corte time.Time) (int, error) {
	entradas, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, fmt.Errorf("ler %s: %w", c.dir, err)
	}
	apagados := 0
	var erros []error
	for _, f := range entradas {
		if !f.Type().IsRegular() || !ficheiroDeExportacao(f.Name()) {
			continue
		}
		info, err := f.Info()
		if err == nil && info.ModTime().Before(corte) {
			if err = os.Remove(filepath.Join(c.dir, f.Name())); err == nil {
				apagados++
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			erros = append(erros, err)
		}
	}
	return apagados, errors.Join(erros...)
}

func ficheiroDeExportacao(nome string) bool {
	if strings.HasPrefix(nome, ".exportacao-") {
		return true
	}
	ext := filepath.Ext(nome)
	return (ext == ".csv" || ext == ".json") && mensagens.IDValido(strings.TrimSuffix(nome, ext))
}
