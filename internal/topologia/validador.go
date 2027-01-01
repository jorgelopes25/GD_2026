// Package topologia valida a configuração física do terminal (C3, T21). As funções são puras: recebem a topologia
// completa em memória e, para as regras de conflito, os números que vêm do C9 (atribuições e ocupação).
package topologia

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// ErroTopologia diz porque uma alteração foi recusada. Codigo é INVALIDO (a configuração não faz sentido) ou
// CONFLITO (faz sentido, mas há atribuições ou ocupação que a impedem).
type ErroTopologia struct {
	Codigo  mensagens.CodigoResposta
	Detalhe string
}

func (e *ErroTopologia) Error() string { return string(e.Codigo) + ": " + e.Detalhe }

func invalido(format string, args ...any) error {
	return &ErroTopologia{Codigo: mensagens.CodigoInvalido, Detalhe: fmt.Sprintf(format, args...)}
}

func conflito(format string, args ...any) error {
	return &ErroTopologia{Codigo: mensagens.CodigoConflito, Detalhe: fmt.Sprintf(format, args...)}
}

// tamanhoMaxId é o comprimento máximo de um identificador da topologia.
const tamanhoMaxId = 64

// idValido: maiúsculas, dígitos e hífen (ex.: CAIS03, SENSOR-CAIS03, ACESSO-N).
var idValido = regexp.MustCompile(`^[A-Z0-9-]+$`)

// ValidarTopologia aplica as regras estruturais a uma topologia completa: identificadores, enums, capacidades,
// referências entre elementos e compatibilidade de tipo (sensor de vaga só em cais e lugares, cancela só em acessos,
// atuador só em cais). Os erros são sempre INVALIDO.
func ValidarTopologia(t dadosref.Topologia) error {
	if err := t.Validar(); err != nil {
		return invalido("%v", err)
	}
	espacos := make(map[string]mensagens.Espaco, len(t.Espacos))
	for _, e := range t.Espacos {
		if err := validarId("espaco_id", e.EspacoID); err != nil {
			return err
		}
		if (e.Tipo == mensagens.EspacoCais || e.Tipo == mensagens.EspacoLugar) && len(e.TiposViatura) == 0 {
			return invalido("espaço %s: tipos_viatura não pode estar vazio para %s", e.EspacoID, e.Tipo)
		}
		espacos[e.EspacoID] = e
	}
	if err := validarId("parque_id", t.Parque.ParqueID); err != nil {
		return err
	}
	for _, f := range t.Fontes {
		if err := validarId("fonte_id", f.FonteID); err != nil {
			return err
		}
		esp := espacos[f.EspacoID]
		switch f.TipoFonte {
		case mensagens.FonteSensorVaga:
			if esp.Tipo != mensagens.EspacoCais && esp.Tipo != mensagens.EspacoLugar {
				return invalido("fonte %s: SENSOR_VAGA só pode estar em cais ou lugares, não em %s", f.FonteID, esp.Tipo)
			}
		case mensagens.FonteCancela:
			if esp.Tipo != mensagens.EspacoAcesso {
				return invalido("fonte %s: CANCELA só pode estar num acesso, não em %s", f.FonteID, esp.Tipo)
			}
		}
	}
	for _, a := range t.Atuadores {
		if err := validarId("atuador_id", a.AtuadorID); err != nil {
			return err
		}
		if esp := espacos[a.EspacoID]; esp.Tipo != mensagens.EspacoCais {
			return invalido("atuador %s: só pode estar num cais, não em %s", a.AtuadorID, esp.Tipo)
		}
	}
	return nil
}

func validarId(campo, id string) error {
	if len(id) == 0 || len(id) > tamanhoMaxId || !idValido.MatchString(id) {
		return invalido("%s %q: tem de ter entre 1 e %d caracteres de A-Z, 0-9 e hífen", campo, id, tamanhoMaxId)
	}
	return nil
}

// ValidarRemocaoEspaco recusa remover um espaço que ainda tem fontes ou atuadores ligados, ou atribuições ativas.
func ValidarRemocaoEspaco(t dadosref.Topologia, espacoID string, atribuicoesAtivas int) error {
	existe := false
	for _, e := range t.Espacos {
		if e.EspacoID == espacoID {
			existe = true
		}
	}
	if !existe {
		return invalido("espaço %s não existe", espacoID)
	}
	fontes, atuadores := 0, 0
	for _, f := range t.Fontes {
		if f.EspacoID == espacoID {
			fontes++
		}
	}
	for _, a := range t.Atuadores {
		if a.EspacoID == espacoID {
			atuadores++
		}
	}
	if fontes+atuadores > 0 {
		return conflito("espaço %s tem %d fontes e %d atuadores associados", espacoID, fontes, atuadores)
	}
	if atribuicoesAtivas > 0 {
		return conflito("espaço %s tem %d atribuições ativas", espacoID, atribuicoesAtivas)
	}
	return nil
}

// ValidarAlteracaoEspaco recusa pôr um espaço em FECHADO ou MANUTENCAO enquanto tiver atribuições ativas.
func ValidarAlteracaoEspaco(atual, novo mensagens.Espaco, atribuicoesAtivas int) error {
	if novo.EstadoOperacional == atual.EstadoOperacional {
		return nil
	}
	if (novo.EstadoOperacional == mensagens.OperacionalFechado || novo.EstadoOperacional == mensagens.OperacionalManutencao) &&
		atribuicoesAtivas > 0 {
		return conflito("espaço %s não pode ficar %s: tem %d atribuições ativas", novo.EspacoID, novo.EstadoOperacional, atribuicoesAtivas)
	}
	return nil
}

// ValidarCapacidadeParque recusa reduzir a capacidade do parque abaixo do número de viaturas ocupadas agora.
func ValidarCapacidadeParque(novaCapacidade, ocupadosAtuais int) error {
	if novaCapacidade < 1 {
		return invalido("capacidade_viaturas tem de ser pelo menos 1")
	}
	if novaCapacidade < ocupadosAtuais {
		return conflito("capacidade %d abaixo das %d viaturas ocupadas agora", novaCapacidade, ocupadosAtuais)
	}
	return nil
}

// Copiar devolve uma cópia independente da topologia (para validar uma alteração sem tocar na original).
func Copiar(t dadosref.Topologia) (dadosref.Topologia, error) {
	b, err := json.Marshal(t)
	if err != nil {
		return dadosref.Topologia{}, fmt.Errorf("copiar topologia: %w", err)
	}
	var c dadosref.Topologia
	if err := json.Unmarshal(b, &c); err != nil {
		return dadosref.Topologia{}, fmt.Errorf("copiar topologia: %w", err)
	}
	return c, nil
}
