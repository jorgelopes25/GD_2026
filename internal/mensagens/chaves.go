package mensagens

// Funções de chave de partição. Garantem que a mesma entidade cai sempre na mesma partição.

// ChaveConfiguracao devolve a chave do tópico configuracao, por exemplo "ESPACO:CAIS03".
func ChaveConfiguracao(tipo, id string) string {
	return string(tipo) + ":" + id
}

// ChaveParque devolve a chave de estado de um parque, por exemplo "PARQUE:CCTB".
func ChaveParque(id string) string {
	return "PARQUE:" + id
}

// ChaveResposta devolve a chave de uma resposta, por exemplo "c0-gateway/abc".
// Permite a cada réplica consumir só as respostas que pediu.
func ChaveResposta(origem, instancia string) string {
	return origem + "/" + instancia
}

// ChaveIndicador devolve a chave do tópico indicadores, por exemplo "taxa_ocupacao|CAIS03".
func ChaveIndicador(nome, ambito string) string {
	return nome + "|" + ambito
}
