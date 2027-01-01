package mensagens

import "time"

// ComandoAtuacao é um estado enviado pelo C4 ao C8 para um painel de sinalização (tópico comandos-atuacao, compactado, chave atuador_id).
type ComandoAtuacao struct {
	ComandoID      string            `json:"comando_id"`
	AtuadorID      string            `json:"atuador_id"`
	EstadoDesejado EstadoSinalizacao `json:"estado_desejado"`
	Texto          string            `json:"texto"`
	Versao         int64             `json:"versao"`
	EmitidoEm      time.Time         `json:"emitido_em"`
	ValidadeS      int               `json:"validade_s"`
}

// Validar verifica os identificadores, o estado desejado, a versão, a validade e o instante.
func (c ComandoAtuacao) Validar() error {
	if err := exigirTexto("comando_id", c.ComandoID); err != nil {
		return err
	}
	if err := exigirTexto("atuador_id", c.AtuadorID); err != nil {
		return err
	}
	if err := exigirEnum("estado_desejado", c.EstadoDesejado); err != nil {
		return err
	}
	if c.Versao < 1 {
		return valorInvalido("versao")
	}
	if c.ValidadeS < 1 {
		return valorInvalido("validade_s")
	}
	return exigirInstante("emitido_em", c.EmitidoEm)
}

// ConfirmacaoAtuacao é a resposta do C8 a um comando de atuação (tópico confirmacoes-atuacao, chave atuador_id).
type ConfirmacaoAtuacao struct {
	ComandoID    string             `json:"comando_id"`
	AtuadorID    string             `json:"atuador_id"`
	Versao       int64              `json:"versao"`
	Resultado    EstadoComando      `json:"resultado"`
	EstadoLido   *EstadoSinalizacao `json:"estado_lido"`
	LatenciaMs   int                `json:"latencia_ms"`
	Erro         string             `json:"erro"`
	ConfirmadoEm time.Time          `json:"confirmado_em"`
}

// Validar verifica os identificadores, a versão, o resultado, o estado lido (se existir) e a latência.
func (c ConfirmacaoAtuacao) Validar() error {
	if err := exigirTexto("comando_id", c.ComandoID); err != nil {
		return err
	}
	if err := exigirTexto("atuador_id", c.AtuadorID); err != nil {
		return err
	}
	if c.Versao < 1 {
		return valorInvalido("versao")
	}
	if err := exigirEnum("resultado", c.Resultado); err != nil {
		return err
	}
	if c.EstadoLido != nil {
		if err := exigirEnum("estado_lido", *c.EstadoLido); err != nil {
			return err
		}
	}
	if c.LatenciaMs < 0 {
		return valorInvalido("latencia_ms")
	}
	return exigirInstante("confirmado_em", c.ConfirmadoEm)
}
