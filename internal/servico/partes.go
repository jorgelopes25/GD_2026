package servico

import (
	"context"
	"errors"
	"fmt"
)

// CorrerPartes corre cada parte na sua goroutine. Quando uma termina com erro, cancela as outras, espera por
// elas e devolve esse erro; quando o contexto termina, devolve nil.
func CorrerPartes(ctx context.Context, partes map[string]func(context.Context) error) error {
	ctx, cancelar := context.WithCancel(ctx)
	defer cancelar()
	type fim struct {
		nome string
		err  error
	}
	fins := make(chan fim, len(partes))
	for nome, parte := range partes {
		go func() { fins <- fim{nome, parte(ctx)} }()
	}
	var primeiro error
	for range partes {
		f := <-fins
		if primeiro == nil && f.err != nil && !errors.Is(f.err, context.Canceled) {
			primeiro = fmt.Errorf("a parte %s parou: %w", f.nome, f.err)
		}
		if primeiro == nil && f.err == nil && ctx.Err() == nil {
			primeiro = fmt.Errorf("a parte %s terminou sem erro antes do fim do serviço", f.nome)
		}
		cancelar()
	}
	return primeiro
}
