package acessobd

import (
	"errors"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

func TestCodigosDeRespostaViramErrosComparaveis(t *testing.T) {
	casos := map[mensagens.CodigoResposta]error{
		mensagens.CodigoNaoEncontrado: ErrNaoEncontrado,
		mensagens.CodigoConflito:      ErrConflito,
		mensagens.CodigoDuplicado:     ErrDuplicado,
		mensagens.CodigoInvalido:      ErrInvalido,
		mensagens.CodigoErroInterno:   ErrInterno,
	}
	for codigo, esperado := range casos {
		err := erroDoCodigo(codigo, "estado.obter", "detalhe")
		if !errors.Is(err, esperado) {
			t.Errorf("código %s: %v não é %v", codigo, err, esperado)
		}
	}
}
