package mensagens

import (
	"fmt"
	"strings"
	"time"
)

// ErroValidacao diz qual o campo que falhou e o motivo, para o C1 registar a anomalia.
type ErroValidacao struct {
	Motivo MotivoAnomalia
	Campo  string
}

// Error implementa error.
func (e *ErroValidacao) Error() string {
	return fmt.Sprintf("campo %q: %s", e.Campo, e.Motivo)
}

func campoEmFalta(campo string) error {
	return &ErroValidacao{Motivo: MotivoCampoEmFalta, Campo: campo}
}

func valorInvalido(campo string) error {
	return &ErroValidacao{Motivo: MotivoValorInvalido, Campo: campo}
}

// exigirTexto falha se o texto estiver vazio ou só com espaços.
func exigirTexto(campo, valor string) error {
	if strings.TrimSpace(valor) == "" {
		return campoEmFalta(campo)
	}
	return nil
}

// exigirEnum falha se o valor estiver vazio (campo em falta) ou não for um valor conhecido.
func exigirEnum[T interface {
	~string
	Valido() bool
}](campo string, valor T) error {
	if valor == "" {
		return campoEmFalta(campo)
	}
	if !valor.Valido() {
		return valorInvalido(campo)
	}
	return nil
}

// exigirEnumOpcional aceita o valor vazio; se vier preenchido, tem de ser conhecido.
func exigirEnumOpcional[T interface {
	~string
	Valido() bool
}](campo string, valor T) error {
	if valor == "" {
		return nil
	}
	if !valor.Valido() {
		return valorInvalido(campo)
	}
	return nil
}

// exigirInstante falha se o instante não estiver preenchido.
func exigirInstante(campo string, t time.Time) error {
	if t.IsZero() {
		return campoEmFalta(campo)
	}
	return nil
}

// exigirPositivo falha se o número não for maior que zero.
func exigirPositivo(campo string, valor float64) error {
	if valor <= 0 {
		return valorInvalido(campo)
	}
	return nil
}
