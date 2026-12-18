package main

import "encoding/json"

// Projecoes é a leitura que as rotas GET fazem. A T24 implementa-a a partir dos tópicos (estado, alocacoes,
// alertas, previsoes, indicadores, configuracao). Até lá, o C0 responde com listas vazias.
type Projecoes interface {
	// Lista devolve os itens de um tipo de projeção (por exemplo "ESPACO", "ATRIBUICAO").
	Lista(tipo string) []json.RawMessage
}

// projecoesVazias é a implementação provisória: nada está projetado ainda.
type projecoesVazias struct{}

func (projecoesVazias) Lista(string) []json.RawMessage { return []json.RawMessage{} }

// filtrarPorCampo devolve os itens cujo campo de texto de primeiro nível é igual ao valor.
// Campo vazio ou valor vazio: devolve tudo.
func filtrarPorCampo(itens []json.RawMessage, campo, valor string) []json.RawMessage {
	if campo == "" || valor == "" {
		return itens
	}
	out := []json.RawMessage{}
	for _, it := range itens {
		var m map[string]any
		if json.Unmarshal(it, &m) != nil {
			continue
		}
		if s, ok := m[campo].(string); ok && s == valor {
			out = append(out, it)
		}
	}
	return out
}
