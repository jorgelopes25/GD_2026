package mensagens

// As constantes levam prefixo porque vários enums partilham valores (LIVRE, OCUPADO, ATIVO...).

// TipoEvento é o tipo de um evento físico (Tabela 5 do relatório).
type TipoEvento string

const (
	EventoEntrada    TipoEvento = "ENTRADA"
	EventoSaida      TipoEvento = "SAIDA"
	EventoOcupacao   TipoEvento = "OCUPACAO"
	EventoLibertacao TipoEvento = "LIBERTACAO"
)

// Valido diz se o valor é um dos tipos de evento conhecidos.
func (t TipoEvento) Valido() bool {
	switch t {
	case EventoEntrada, EventoSaida, EventoOcupacao, EventoLibertacao:
		return true
	}
	return false
}

// EstadoEspaco é o estado de um cais, lugar ou acesso.
type EstadoEspaco string

const (
	EspacoOcupado      EstadoEspaco = "OCUPADO"
	EspacoLivre        EstadoEspaco = "LIVRE"
	EspacoDesconhecido EstadoEspaco = "DESCONHECIDO"
)

// Valido diz se o valor é um dos estados de espaço conhecidos.
func (e EstadoEspaco) Valido() bool {
	switch e {
	case EspacoOcupado, EspacoLivre, EspacoDesconhecido:
		return true
	}
	return false
}

// SyncStatus indica se o estado de um espaço está atualizado com a fonte.
type SyncStatus string

const (
	SincSincronizado  SyncStatus = "SINCRONIZADO"
	SincDesatualizado SyncStatus = "DESATUALIZADO"
	SincIndisponivel  SyncStatus = "INDISPONIVEL"
)

// Valido diz se o valor é um estado de sincronização conhecido.
func (s SyncStatus) Valido() bool {
	switch s {
	case SincSincronizado, SincDesatualizado, SincIndisponivel:
		return true
	}
	return false
}

// TipoEspaco é a categoria de um espaço da topologia.
type TipoEspaco string

const (
	EspacoCais   TipoEspaco = "CAIS"
	EspacoLugar  TipoEspaco = "LUGAR"
	EspacoAcesso TipoEspaco = "ACESSO"
)

// Valido diz se o valor é uma categoria de espaço conhecida.
func (t TipoEspaco) Valido() bool {
	switch t {
	case EspacoCais, EspacoLugar, EspacoAcesso:
		return true
	}
	return false
}

// TipoFonte é o tipo de dispositivo que produz eventos.
type TipoFonte string

const (
	FonteSensorVaga TipoFonte = "SENSOR_VAGA"
	FonteCancela    TipoFonte = "CANCELA"
	FonteGPS        TipoFonte = "GPS"
)

// Valido diz se o valor é um tipo de fonte conhecido.
func (t TipoFonte) Valido() bool {
	switch t {
	case FonteSensorVaga, FonteCancela, FonteGPS:
		return true
	}
	return false
}

// TipoViatura é a classe de uma viatura da escala.
type TipoViatura string

const (
	ViaturaMini        TipoViatura = "MINI"
	ViaturaUrbano      TipoViatura = "URBANO"
	ViaturaInterurbano TipoViatura = "INTERURBANO"
	ViaturaArticulado  TipoViatura = "ARTICULADO"
	ViaturaTurismo     TipoViatura = "TURISMO"
)

// Valido diz se o valor é uma classe de viatura conhecida.
func (t TipoViatura) Valido() bool {
	switch t {
	case ViaturaMini, ViaturaUrbano, ViaturaInterurbano, ViaturaArticulado, ViaturaTurismo:
		return true
	}
	return false
}

// EstadoOperacional é a disponibilidade de um espaço para atribuição.
type EstadoOperacional string

const (
	OperacionalAtivo      EstadoOperacional = "ATIVO"
	OperacionalManutencao EstadoOperacional = "MANUTENCAO"
	OperacionalFechado    EstadoOperacional = "FECHADO"
)

// Valido diz se o valor é um estado operacional conhecido.
func (e EstadoOperacional) Valido() bool {
	switch e {
	case OperacionalAtivo, OperacionalManutencao, OperacionalFechado:
		return true
	}
	return false
}

// EstadoAtribuicao é o ciclo de vida de uma atribuição de espaço a um serviço.
type EstadoAtribuicao string

const (
	AtribuicaoProposta  EstadoAtribuicao = "PROPOSTA"
	AtribuicaoAtiva     EstadoAtribuicao = "ATIVA"
	AtribuicaoEmCurso   EstadoAtribuicao = "EM_CURSO"
	AtribuicaoTerminada EstadoAtribuicao = "TERMINADA"
	AtribuicaoRealocada EstadoAtribuicao = "REALOCADA"
	AtribuicaoCancelada EstadoAtribuicao = "CANCELADA"
)

// Valido diz se o valor é um estado de atribuição conhecido.
func (e EstadoAtribuicao) Valido() bool {
	switch e {
	case AtribuicaoProposta, AtribuicaoAtiva, AtribuicaoEmCurso,
		AtribuicaoTerminada, AtribuicaoRealocada, AtribuicaoCancelada:
		return true
	}
	return false
}

// TipoEventoAlocacao é o tipo de um registo do histórico de alocação.
type TipoEventoAlocacao string

const (
	EventoAlocAtribuicao         TipoEventoAlocacao = "ATRIBUICAO"
	EventoAlocPropostaRealocacao TipoEventoAlocacao = "PROPOSTA_REALOCACAO"
	EventoAlocDecisao            TipoEventoAlocacao = "DECISAO"
	EventoAlocInicio             TipoEventoAlocacao = "INICIO"
	EventoAlocTermino            TipoEventoAlocacao = "TERMINO"
	EventoAlocConflito           TipoEventoAlocacao = "CONFLITO"
	EventoAlocSemEspaco          TipoEventoAlocacao = "SEM_ESPACO"
)

// Valido diz se o valor é um tipo de evento de alocação conhecido.
func (t TipoEventoAlocacao) Valido() bool {
	switch t {
	case EventoAlocAtribuicao, EventoAlocPropostaRealocacao, EventoAlocDecisao,
		EventoAlocInicio, EventoAlocTermino, EventoAlocConflito, EventoAlocSemEspaco:
		return true
	}
	return false
}

// Severidade classifica um alerta.
type Severidade string

const (
	SeveridadeInfo    Severidade = "INFO"
	SeveridadeAviso   Severidade = "AVISO"
	SeveridadeCritico Severidade = "CRITICO"
)

// Valido diz se o valor é uma severidade conhecida.
func (s Severidade) Valido() bool {
	switch s {
	case SeveridadeInfo, SeveridadeAviso, SeveridadeCritico:
		return true
	}
	return false
}

// EstadoAlerta é o ciclo de vida de um alerta.
type EstadoAlerta string

const (
	AlertaAtivo       EstadoAlerta = "ATIVO"
	AlertaReconhecido EstadoAlerta = "RECONHECIDO"
	AlertaResolvido   EstadoAlerta = "RESOLVIDO"
)

// Valido diz se o valor é um estado de alerta conhecido.
func (e EstadoAlerta) Valido() bool {
	switch e {
	case AlertaAtivo, AlertaReconhecido, AlertaResolvido:
		return true
	}
	return false
}

// MotivoAnomalia diz porque um evento ou mensagem foi rejeitado.
type MotivoAnomalia string

const (
	MotivoJSONInvalido       MotivoAnomalia = "JSON_INVALIDO"
	MotivoCampoEmFalta       MotivoAnomalia = "CAMPO_EM_FALTA"
	MotivoValorInvalido      MotivoAnomalia = "VALOR_INVALIDO"
	MotivoTimestampFuturo    MotivoAnomalia = "TIMESTAMP_FUTURO"
	MotivoTimestampAntigo    MotivoAnomalia = "TIMESTAMP_ANTIGO"
	MotivoSensorDesconhecido MotivoAnomalia = "SENSOR_DESCONHECIDO"
	MotivoFonteInativa       MotivoAnomalia = "FONTE_INATIVA"
	MotivoEspacoIncoerente   MotivoAnomalia = "ESPACO_INCOERENTE"
	MotivoTipoIncompativel   MotivoAnomalia = "TIPO_INCOMPATIVEL"
	MotivoDuplicado          MotivoAnomalia = "DUPLICADO"
	MotivoForaDeSequencia    MotivoAnomalia = "FORA_DE_SEQUENCIA"
	MotivoFonteIndisponivel  MotivoAnomalia = "FONTE_INDISPONIVEL"
	MotivoCapacidadeExcedida MotivoAnomalia = "CAPACIDADE_EXCEDIDA"
	MotivoTransicaoInvalida  MotivoAnomalia = "TRANSICAO_INVALIDA"
)

// Valido diz se o valor é um motivo de anomalia conhecido.
func (m MotivoAnomalia) Valido() bool {
	switch m {
	case MotivoJSONInvalido, MotivoCampoEmFalta, MotivoValorInvalido,
		MotivoTimestampFuturo, MotivoTimestampAntigo, MotivoSensorDesconhecido,
		MotivoFonteInativa, MotivoEspacoIncoerente, MotivoTipoIncompativel,
		MotivoDuplicado, MotivoForaDeSequencia, MotivoFonteIndisponivel,
		MotivoCapacidadeExcedida, MotivoTransicaoInvalida:
		return true
	}
	return false
}

// EstadoSinalizacao é o estado que se envia a um painel de sinalização (atuador SINALIZACAO).
type EstadoSinalizacao string

const (
	SinalLivre     EstadoSinalizacao = "LIVRE"
	SinalAtribuido EstadoSinalizacao = "ATRIBUIDO"
	SinalOcupado   EstadoSinalizacao = "OCUPADO"
	SinalAlerta    EstadoSinalizacao = "ALERTA"
)

// Valido diz se o valor é um estado de sinalização conhecido.
func (e EstadoSinalizacao) Valido() bool {
	switch e {
	case SinalLivre, SinalAtribuido, SinalOcupado, SinalAlerta:
		return true
	}
	return false
}

// EstadoComando é o resultado de um comando de sinalização.
type EstadoComando string

const (
	ComandoPendente   EstadoComando = "PENDENTE"
	ComandoConfirmado EstadoComando = "CONFIRMADO"
	ComandoFalhado    EstadoComando = "FALHADO"
	ComandoExpirado   EstadoComando = "EXPIRADO"
	ComandoRecusado   EstadoComando = "RECUSADO"
)

// Valido diz se o valor é um estado de comando conhecido.
func (e EstadoComando) Valido() bool {
	switch e {
	case ComandoPendente, ComandoConfirmado, ComandoFalhado, ComandoExpirado, ComandoRecusado:
		return true
	}
	return false
}

// TipoElemento é o tipo de um elemento de configuração publicado no tópico configuracao.
type TipoElemento string

const (
	ElementoParque  TipoElemento = "PARQUE"
	ElementoEspaco  TipoElemento = "ESPACO"
	ElementoFonte   TipoElemento = "FONTE"
	ElementoAtuador TipoElemento = "ATUADOR"
	ElementoVia     TipoElemento = "VIA"
)

// Valido diz se o valor é um tipo de elemento de configuração conhecido.
func (t TipoElemento) Valido() bool {
	switch t {
	case ElementoParque, ElementoEspaco, ElementoFonte, ElementoAtuador, ElementoVia:
		return true
	}
	return false
}

// TipoAtuador é o tipo de atuador. Só SINALIZACAO existe (RNF12, decisão D2).
type TipoAtuador string

const AtuadorSinalizacao TipoAtuador = "SINALIZACAO"

// Valido diz se o valor é um tipo de atuador permitido.
func (t TipoAtuador) Valido() bool {
	return t == AtuadorSinalizacao
}

// CodigoResposta é o código devolvido numa resposta do Gestor ou do acesso a dados.
type CodigoResposta string

const (
	CodigoOK            CodigoResposta = "OK"
	CodigoInvalido      CodigoResposta = "INVALIDO"
	CodigoNaoEncontrado CodigoResposta = "NAO_ENCONTRADO"
	CodigoConflito      CodigoResposta = "CONFLITO"
	CodigoProibido      CodigoResposta = "PROIBIDO"
	CodigoErroInterno   CodigoResposta = "ERRO_INTERNO"
	CodigoDuplicado     CodigoResposta = "DUPLICADO"
)

// Valido diz se o valor é um código de resposta conhecido.
func (c CodigoResposta) Valido() bool {
	switch c {
	case CodigoOK, CodigoInvalido, CodigoNaoEncontrado, CodigoConflito,
		CodigoProibido, CodigoErroInterno, CodigoDuplicado:
		return true
	}
	return false
}
