package mensagens

import "testing"

// Os valores de cada enum seguem a especificação da T03. Um valor a mais ou a menos é erro.
func TestEnumsAceitamSoOsValoresDaEspecificacao(t *testing.T) {
	casos := []struct {
		nome    string
		valores []string
		valido  func(string) bool
	}{
		{"TipoEvento", []string{"ENTRADA", "SAIDA", "OCUPACAO", "LIBERTACAO"},
			func(s string) bool { return TipoEvento(s).Valido() }},
		{"EstadoEspaco", []string{"OCUPADO", "LIVRE", "DESCONHECIDO"},
			func(s string) bool { return EstadoEspaco(s).Valido() }},
		{"SyncStatus", []string{"SINCRONIZADO", "DESATUALIZADO", "INDISPONIVEL"},
			func(s string) bool { return SyncStatus(s).Valido() }},
		{"TipoEspaco", []string{"CAIS", "LUGAR", "ACESSO"},
			func(s string) bool { return TipoEspaco(s).Valido() }},
		{"TipoFonte", []string{"SENSOR_VAGA", "CANCELA", "GPS"},
			func(s string) bool { return TipoFonte(s).Valido() }},
		{"TipoViatura", []string{"MINI", "URBANO", "INTERURBANO", "ARTICULADO", "TURISMO"},
			func(s string) bool { return TipoViatura(s).Valido() }},
		{"EstadoOperacional", []string{"ATIVO", "MANUTENCAO", "FECHADO"},
			func(s string) bool { return EstadoOperacional(s).Valido() }},
		{"EstadoAtribuicao", []string{"PROPOSTA", "ATIVA", "EM_CURSO", "TERMINADA", "REALOCADA", "CANCELADA"},
			func(s string) bool { return EstadoAtribuicao(s).Valido() }},
		{"TipoEventoAlocacao", []string{"ATRIBUICAO", "PROPOSTA_REALOCACAO", "DECISAO", "INICIO", "TERMINO", "CONFLITO", "SEM_ESPACO"},
			func(s string) bool { return TipoEventoAlocacao(s).Valido() }},
		{"Severidade", []string{"INFO", "AVISO", "CRITICO"},
			func(s string) bool { return Severidade(s).Valido() }},
		{"EstadoAlerta", []string{"ATIVO", "RECONHECIDO", "RESOLVIDO"},
			func(s string) bool { return EstadoAlerta(s).Valido() }},
		{"MotivoAnomalia", []string{"JSON_INVALIDO", "CAMPO_EM_FALTA", "VALOR_INVALIDO", "TIMESTAMP_FUTURO",
			"TIMESTAMP_ANTIGO", "SENSOR_DESCONHECIDO", "FONTE_INATIVA", "ESPACO_INCOERENTE", "TIPO_INCOMPATIVEL",
			"DUPLICADO", "FORA_DE_SEQUENCIA", "FONTE_INDISPONIVEL", "CAPACIDADE_EXCEDIDA", "TRANSICAO_INVALIDA"},
			func(s string) bool { return MotivoAnomalia(s).Valido() }},
		{"EstadoSinalizacao", []string{"LIVRE", "ATRIBUIDO", "OCUPADO", "ALERTA"},
			func(s string) bool { return EstadoSinalizacao(s).Valido() }},
		{"EstadoComando", []string{"PENDENTE", "CONFIRMADO", "FALHADO", "EXPIRADO", "RECUSADO"},
			func(s string) bool { return EstadoComando(s).Valido() }},
		{"TipoElemento", []string{"PARQUE", "ESPACO", "FONTE", "ATUADOR", "VIA"},
			func(s string) bool { return TipoElemento(s).Valido() }},
		{"TipoAtuador", []string{"SINALIZACAO"},
			func(s string) bool { return TipoAtuador(s).Valido() }},
		{"CodigoResposta", []string{"OK", "INVALIDO", "NAO_ENCONTRADO", "CONFLITO", "PROIBIDO", "ERRO_INTERNO", "DUPLICADO"},
			func(s string) bool { return CodigoResposta(s).Valido() }},
	}
	for _, c := range casos {
		for _, v := range c.valores {
			if !c.valido(v) {
				t.Errorf("%s: %q deveria ser válido", c.nome, v)
			}
		}
		for _, invalido := range []string{"", "XPTO", "ok", "Ocupado"} {
			if c.valido(invalido) {
				t.Errorf("%s: %q não deveria ser válido", c.nome, invalido)
			}
		}
	}
}
