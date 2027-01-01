package mensagens

import "time"

// PontoPrevisao é a lotação prevista para um horizonte (minutos à frente).
type PontoPrevisao struct {
	HorizonteMin     int     `json:"horizonte_min"`
	OcupacaoPrevista int     `json:"ocupacao_prevista"`
	Capacidade       int     `json:"capacidade"`
	Taxa             float64 `json:"taxa"`
	RiscoSaturacao   bool    `json:"risco_saturacao"`
}

// Validar verifica o horizonte, as contagens e a taxa.
func (p PontoPrevisao) Validar() error {
	if p.HorizonteMin < 0 {
		return valorInvalido("horizonte_min")
	}
	if p.OcupacaoPrevista < 0 {
		return valorInvalido("ocupacao_prevista")
	}
	if p.Capacidade < 1 {
		return valorInvalido("capacidade")
	}
	if p.Taxa < 0 {
		return valorInvalido("taxa")
	}
	return nil
}

// Previsao é a previsão de lotação de um tipo de espaço (tópico previsoes, chave TIPO:<tipo_espaco>).
type Previsao struct {
	PrevisaoID  string          `json:"previsao_id"`
	TipoEspaco  TipoEspaco      `json:"tipo_espaco"`
	CalculadaEm time.Time       `json:"calculada_em"`
	Pontos      []PontoPrevisao `json:"pontos"`
}

// Validar verifica o identificador, o tipo de espaco, o instante e cada ponto.
func (p Previsao) Validar() error {
	if err := exigirTexto("previsao_id", p.PrevisaoID); err != nil {
		return err
	}
	if err := exigirEnum("tipo_espaco", p.TipoEspaco); err != nil {
		return err
	}
	if err := exigirInstante("calculada_em", p.CalculadaEm); err != nil {
		return err
	}
	for _, ponto := range p.Pontos {
		if err := ponto.Validar(); err != nil {
			return err
		}
	}
	return nil
}

// Indicador é um valor calculado para um período e âmbito (tópico indicadores, chave nome|ambito).
type Indicador struct {
	Nome          string    `json:"nome"`
	Ambito        string    `json:"ambito"`
	Valor         float64   `json:"valor"`
	Unidade       string    `json:"unidade"`
	PeriodoInicio time.Time `json:"periodo_inicio"`
	PeriodoFim    time.Time `json:"periodo_fim"`
	ValorAnterior *float64  `json:"valor_anterior"`
	VariacaoPct   *float64  `json:"variacao_pct"`
	CalculadoEm   time.Time `json:"calculado_em"`
}

// Validar verifica o nome, o âmbito, o período e o instante de cálculo.
func (i Indicador) Validar() error {
	if err := exigirTexto("nome", i.Nome); err != nil {
		return err
	}
	if err := exigirTexto("ambito", i.Ambito); err != nil {
		return err
	}
	if err := exigirInstante("periodo_inicio", i.PeriodoInicio); err != nil {
		return err
	}
	if err := exigirInstante("periodo_fim", i.PeriodoFim); err != nil {
		return err
	}
	return exigirInstante("calculado_em", i.CalculadoEm)
}

// Alerta é um alerta emitido pelo C6 (tópico alertas, chave alerta_id).
type Alerta struct {
	AlertaID    string       `json:"alerta_id"`
	RegraID     string       `json:"regra_id"`
	RegraVersao int          `json:"regra_versao"`
	Severidade  Severidade   `json:"severidade"`
	Referencia  string       `json:"referencia"`
	Titulo      string       `json:"titulo"`
	Descricao   string       `json:"descricao"`
	Estado      EstadoAlerta `json:"estado"`
	EmitidoEm   time.Time    `json:"emitido_em"`
	AlteradoEm  time.Time    `json:"alterado_em"`
}

// Validar verifica o identificador, a regra, a severidade, o estado e os instantes.
func (a Alerta) Validar() error {
	if err := exigirTexto("alerta_id", a.AlertaID); err != nil {
		return err
	}
	if err := exigirTexto("regra_id", a.RegraID); err != nil {
		return err
	}
	if a.RegraVersao < 1 {
		return valorInvalido("regra_versao")
	}
	if err := exigirEnum("severidade", a.Severidade); err != nil {
		return err
	}
	if err := exigirTexto("titulo", a.Titulo); err != nil {
		return err
	}
	if err := exigirEnum("estado", a.Estado); err != nil {
		return err
	}
	if err := exigirInstante("emitido_em", a.EmitidoEm); err != nil {
		return err
	}
	return exigirInstante("alterado_em", a.AlteradoEm)
}
