package mensagens

// Os 16 tópicos Kafka (contexto, secção 4). Todos com 2 partições.
const (
	TopicoEventosValidados    = "eventos-validados"
	TopicoAnomalias           = "anomalias"
	TopicoEscalas             = "escalas"
	TopicoConfiguracao        = "configuracao"
	TopicoEstado              = "estado"
	TopicoPrevisoes           = "previsoes"
	TopicoAlocacoes           = "alocacoes"
	TopicoAlertas             = "alertas"
	TopicoIndicadores         = "indicadores"
	TopicoComandosGestor      = "comandos-gestor"
	TopicoRespostasGestor     = "respostas-gestor"
	TopicoPedidosBD           = "pedidos-bd"
	TopicoRespostasBD         = "respostas-bd"
	TopicoComandosAtuacao     = "comandos-atuacao"
	TopicoConfirmacoesAtuacao = "confirmacoes-atuacao"
	TopicoSimulacaoResultados = "simulacao-resultados"
)

// Topicos devolve os 16 tópicos, pela mesma ordem da secção 4 do contexto.
func Topicos() []string {
	return []string{
		TopicoEventosValidados, TopicoAnomalias, TopicoEscalas, TopicoConfiguracao,
		TopicoEstado, TopicoPrevisoes, TopicoAlocacoes, TopicoAlertas,
		TopicoIndicadores, TopicoComandosGestor, TopicoRespostasGestor,
		TopicoPedidosBD, TopicoRespostasBD, TopicoComandosAtuacao,
		TopicoConfirmacoesAtuacao, TopicoSimulacaoResultados,
	}
}

// Valores do campo `tipo` do envelope (contexto, secção 4).
const (
	TipoEventoValidado       = "evento_validado"
	TipoAnomalia             = "anomalia"
	TipoEscala               = "escala"
	TipoElementoConfiguracao = "elemento_configuracao"
	TipoEstadoEspaco         = "estado_espaco"
	TipoEstadoParque         = "estado_parque"
	TipoPrevisao             = "previsao"
	TipoEventoAlocacaoMsg    = "evento_alocacao"
	TipoAlerta               = "alerta"
	TipoIndicador            = "indicador"
	TipoComandoGestor        = "comando_gestor"
	TipoRespostaGestor       = "resposta_gestor"
	TipoPedidoBD             = "pedido_bd"
	TipoRespostaBD           = "resposta_bd"
	TipoComandoAtuacao       = "comando_atuacao"
	TipoConfirmacaoAtuacao   = "confirmacao_atuacao"
	TipoResultadoSimulacao   = "resultado_simulacao"
)
