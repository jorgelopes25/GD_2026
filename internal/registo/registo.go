// Package registo cria o logger estruturado (JSON) de cada serviço.
package registo

import (
	"log/slog"
	"os"
	"strings"
)

// Novo cria um logger JSON para stdout com os atributos servico e instancia em todas as linhas.
// nivel aceita debug, info, warn e error; qualquer outro valor usa info.
func Novo(servico, instancia, nivel string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(nivel)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "aviso":
		lvl = slog.LevelWarn
	case "error", "erro":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})
	return slog.New(h).With("servico", servico, "instancia", instancia)
}
