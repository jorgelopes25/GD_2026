package mensagens

import (
	"encoding/json"
	"fmt"
)

// validavel é o que todos os payloads de configuração implementam.
type validavel interface {
	Validar() error
}

// ElementoConfiguracao é a mensagem do tópico configuracao (compactado, chave TIPO:id).
// O campo dados traz a struct do tipo indicado; usa os métodos Parque, Espaco, Fonte e Atuador para a ler.
type ElementoConfiguracao struct {
	Tipo     TipoElemento    `json:"tipo"`
	ID       string          `json:"id"`
	Versao   int             `json:"versao"`
	Removido bool            `json:"removido"`
	Dados    json.RawMessage `json:"dados"`
}

// Validar verifica o tipo, o identificador e a versão do elemento (não valida dados).
func (e ElementoConfiguracao) Validar() error {
	if err := exigirEnum("tipo", e.Tipo); err != nil {
		return err
	}
	if err := exigirTexto("id", e.ID); err != nil {
		return err
	}
	if e.Versao < 1 {
		return valorInvalido("versao")
	}
	return nil
}

// Parque lê os dados de um elemento do tipo PARQUE.
func (e ElementoConfiguracao) Parque() (Parque, error) {
	var d Parque
	return d, e.decodificar(ElementoParque, &d)
}

// Espaco lê os dados de um elemento do tipo ESPACO.
func (e ElementoConfiguracao) Espaco() (Espaco, error) {
	var d Espaco
	return d, e.decodificar(ElementoEspaco, &d)
}

// Fonte lê os dados de um elemento do tipo FONTE.
func (e ElementoConfiguracao) Fonte() (Fonte, error) {
	var d Fonte
	return d, e.decodificar(ElementoFonte, &d)
}

// Atuador lê os dados de um elemento do tipo ATUADOR.
func (e ElementoConfiguracao) Atuador() (Atuador, error) {
	var d Atuador
	return d, e.decodificar(ElementoAtuador, &d)
}

// decodificar confirma o tipo do elemento, lê os dados para destino e valida-os.
func (e ElementoConfiguracao) decodificar(esperado TipoElemento, destino validavel) error {
	if e.Tipo != esperado {
		return fmt.Errorf("elemento %s é do tipo %s, não %s", e.ID, e.Tipo, esperado)
	}
	if len(e.Dados) == 0 {
		return campoEmFalta("dados")
	}
	if err := json.Unmarshal(e.Dados, destino); err != nil {
		return fmt.Errorf("ler dados do elemento %s: %w", e.ID, err)
	}
	return destino.Validar()
}

// Parque é um parque de estacionamento (o terminal, na referência).
type Parque struct {
	ParqueID           string `json:"parque_id"`
	Designacao         string `json:"designacao"`
	CapacidadeViaturas int    `json:"capacidade_viaturas"`
}

// Validar verifica o identificador, a designação e a capacidade.
func (p Parque) Validar() error {
	if err := exigirTexto("parque_id", p.ParqueID); err != nil {
		return err
	}
	if err := exigirTexto("designacao", p.Designacao); err != nil {
		return err
	}
	if p.CapacidadeViaturas < 1 {
		return valorInvalido("capacidade_viaturas")
	}
	return nil
}

// Espaco é um cais, lugar ou acesso.
type Espaco struct {
	EspacoID          string            `json:"espaco_id"`
	Tipo              TipoEspaco        `json:"tipo"`
	Designacao        string            `json:"designacao"`
	Zona              string            `json:"zona"`
	Capacidade        int               `json:"capacidade"`
	ComprimentoMaxM   *float64          `json:"comprimento_max_m"`
	TiposViatura      []TipoViatura     `json:"tipos_viatura"`
	EstadoOperacional EstadoOperacional `json:"estado_operacional"`
}

// Validar verifica o identificador, o tipo, a capacidade, os tipos de viatura e o estado operacional.
func (s Espaco) Validar() error {
	if err := exigirTexto("espaco_id", s.EspacoID); err != nil {
		return err
	}
	if err := exigirEnum("tipo", s.Tipo); err != nil {
		return err
	}
	if err := exigirTexto("designacao", s.Designacao); err != nil {
		return err
	}
	if s.Capacidade < 1 {
		return valorInvalido("capacidade")
	}
	if s.ComprimentoMaxM != nil {
		if err := exigirPositivo("comprimento_max_m", *s.ComprimentoMaxM); err != nil {
			return err
		}
	}
	for _, t := range s.TiposViatura {
		if err := exigirEnum("tipos_viatura", t); err != nil {
			return err
		}
	}
	return exigirEnum("estado_operacional", s.EstadoOperacional)
}

// Fonte é um sensor ou cancela do inventário, ligada a um espaço.
type Fonte struct {
	FonteID              string    `json:"fonte_id"`
	TipoFonte            TipoFonte `json:"tipo_fonte"`
	EspacoID             string    `json:"espaco_id"`
	Ativa                bool      `json:"ativa"`
	IdentificadorExterno *string   `json:"identificador_externo"`
}

// Validar verifica o identificador, o tipo e o espaco associado.
func (f Fonte) Validar() error {
	if err := exigirTexto("fonte_id", f.FonteID); err != nil {
		return err
	}
	if err := exigirEnum("tipo_fonte", f.TipoFonte); err != nil {
		return err
	}
	return exigirTexto("espaco_id", f.EspacoID)
}

// Atuador é um painel de sinalização. Só o tipo SINALIZACAO é aceite (RNF12).
type Atuador struct {
	AtuadorID string      `json:"atuador_id"`
	Tipo      TipoAtuador `json:"tipo"`
	EspacoID  string      `json:"espaco_id"`
	Ativo     bool        `json:"ativo"`
}

// Validar verifica o identificador, o espaço e que o tipo é SINALIZACAO.
func (a Atuador) Validar() error {
	if err := exigirTexto("atuador_id", a.AtuadorID); err != nil {
		return err
	}
	if err := exigirEnum("tipo", a.Tipo); err != nil {
		return err
	}
	return exigirTexto("espaco_id", a.EspacoID)
}
