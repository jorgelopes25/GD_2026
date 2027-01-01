package main

import (
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Permitido é a guarda do RNF12: o C8 só envia um comando se o atuador existir na topologia, for do tipo
// SINALIZACAO, estiver ativo e o estado desejado for um estado de painel. Qualquer outra coisa (uma cancela, uma
// barreira, um sensor, um atuador inventado) é recusada sem envio. É uma função pura, sem rede.
func Permitido(cmd mensagens.ComandoAtuacao, atuadores map[string]mensagens.Atuador) (bool, string) {
	a, ok := atuadores[cmd.AtuadorID]
	switch {
	case !ok:
		return false, "atuador desconhecido: " + cmd.AtuadorID
	case a.Tipo != mensagens.AtuadorSinalizacao:
		return false, "atuador " + cmd.AtuadorID + " não é de sinalização"
	case !a.Ativo:
		return false, "atuador " + cmd.AtuadorID + " inativo"
	case !cmd.EstadoDesejado.Valido():
		return false, "estado desejado inválido: " + string(cmd.EstadoDesejado)
	}
	return true, ""
}
