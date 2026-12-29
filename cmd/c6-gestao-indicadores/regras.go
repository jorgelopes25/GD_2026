package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Métricas das regras EVENTO: <tópico>.<acontecimento>. As das regras LIMIAR são nomes de indicadores (T31).
const (
	MetricaConflito     = "alocacao.CONFLITO"
	MetricaSemEspaco    = "alocacao.SEM_ESPACO"
	MetricaSaturacao    = "previsao.risco_saturacao"
	MetricaIndisponivel = "estado.sync.INDISPONIVEL"
	prefixoAnomalia     = "anomalia." // anomalia.<MOTIVO>.<fonte_id>, ex. anomalia.FONTE_INDISPONIVEL.ESCALAS
	fonteEscalas        = "ESCALAS"
)

// Chave identifica uma condição: só pode haver um alerta aberto (ATIVO ou RECONHECIDO) por chave.
type Chave struct{ RegraID, Referencia string }

// Acontecimento é o que uma mensagem significa para as regras EVENTO: uma condição que começa (dispara) ou que
// deixa de se verificar (Resolve). O título e a descrição só contam quando dispara.
type Acontecimento struct {
	Metrica    string
	Referencia string
	Resolve    bool
	Titulo     string
	Descricao  string
}

// Disparo é uma condição que deve ter um alerta aberto.
type Disparo struct {
	Regra      acessobd.RegraAlerta
	Referencia string
	Titulo     string
	Descricao  string
}

// AcontecimentosDe traduz uma mensagem dos tópicos seguidos pelos alertas. Mensagens que não interessam dão uma
// lista vazia; uma mensagem ilegível dá erro.
func AcontecimentosDe(topico string, env mensagens.Envelope) ([]Acontecimento, error) {
	switch topico {
	case mensagens.TopicoAlocacoes:
		var e mensagens.EventoAlocacao
		if err := mensagens.Desembrulhar(env, mensagens.TipoEventoAlocacaoMsg, &e); err != nil {
			return nil, err
		}
		return deAlocacao(e), nil
	case mensagens.TopicoPrevisoes:
		var p mensagens.Previsao
		if err := mensagens.Desembrulhar(env, mensagens.TipoPrevisao, &p); err != nil {
			return nil, err
		}
		return []Acontecimento{dePrevisao(p)}, nil
	case mensagens.TopicoEstado:
		if env.Tipo == mensagens.TipoEstadoParque {
			return nil, nil
		}
		var m mensagens.EstadoEspacoMsg
		if err := mensagens.Desembrulhar(env, mensagens.TipoEstadoEspaco, &m); err != nil {
			return nil, err
		}
		return deEstado(m), nil
	case mensagens.TopicoAnomalias:
		var a mensagens.Anomalia
		if err := mensagens.Desembrulhar(env, mensagens.TipoAnomalia, &a); err != nil {
			return nil, err
		}
		return deAnomalia(a), nil
	case mensagens.TopicoEscalas:
		// Uma escala publicada quer dizer que o Sistema de Escalas voltou a responder.
		return []Acontecimento{{Metrica: prefixoAnomalia + string(mensagens.MotivoFonteIndisponivel) + "." + fonteEscalas,
			Referencia: "FONTE:" + fonteEscalas, Resolve: true}}, nil
	}
	return nil, nil
}

func deAlocacao(e mensagens.EventoAlocacao) []Acontecimento {
	espaco, servico := e.EspacoID, e.ServicoID
	if e.Atribuicao != nil {
		espaco, servico = e.Atribuicao.EspacoID, e.Atribuicao.ServicoID
	}
	switch e.Tipo {
	case mensagens.EventoAlocConflito:
		return []Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:" + espaco,
			Titulo: "Conflito no " + espaco, Descricao: descricaoOu(e.Descricao, "conflito de ocupação no "+espaco)}}
	case mensagens.EventoAlocSemEspaco:
		return []Acontecimento{{Metrica: MetricaSemEspaco, Referencia: "SERVICO:" + servico,
			Titulo: "Sem cais para " + servico, Descricao: descricaoOu(e.Descricao, "sem cais compatível e livre para "+servico)}}
	case mensagens.EventoAlocDecisao, mensagens.EventoAlocTermino:
		out := []Acontecimento{{Metrica: MetricaConflito, Referencia: "ESPACO:" + espaco, Resolve: true}}
		if e.Atribuicao != nil && e.Atribuicao.Estado == mensagens.AtribuicaoAtiva {
			out = append(out, Acontecimento{Metrica: MetricaSemEspaco, Referencia: "SERVICO:" + servico, Resolve: true})
		}
		return out
	case mensagens.EventoAlocAtribuicao:
		return []Acontecimento{{Metrica: MetricaSemEspaco, Referencia: "SERVICO:" + servico, Resolve: true}}
	}
	return nil
}

func dePrevisao(p mensagens.Previsao) Acontecimento {
	a := Acontecimento{Metrica: MetricaSaturacao, Referencia: "TIPO:" + string(p.TipoEspaco), Resolve: true}
	for _, pt := range p.Pontos {
		if pt.RiscoSaturacao {
			a.Resolve = false
			a.Titulo = "Saturação prevista: " + nomeTipo(p.TipoEspaco)
			a.Descricao = fmt.Sprintf("previstos %d de %d ocupados (%s %%) daqui a %d min",
				pt.OcupacaoPrevista, pt.Capacidade, numero(100*pt.Taxa), pt.HorizonteMin)
			break
		}
	}
	return a
}

func deEstado(m mensagens.EstadoEspacoMsg) []Acontecimento {
	ref := "ESPACO:" + m.EspacoID
	var out []Acontecimento
	if m.Estado == mensagens.EspacoLivre {
		// Um conflito é o cais ocupado quando há uma chegada marcada: livre, já não há conflito. Cobre os
		// conflitos que se resolvem sem DECISAO nem TERMINO sobre este cais (a proposta cancelada é sobre o
		// cais proposto).
		out = append(out, Acontecimento{Metrica: MetricaConflito, Referencia: ref, Resolve: true})
	}
	switch m.SyncStatus {
	case mensagens.SincIndisponivel:
		desc := "sem eventos das fontes do " + m.EspacoID
		if m.UltimoEventoEm != nil {
			desc += " desde " + instante(*m.UltimoEventoEm, m.AlteradoEm)
		}
		out = append(out, Acontecimento{Metrica: MetricaIndisponivel, Referencia: ref, Titulo: "Sensor indisponível no " + m.EspacoID, Descricao: desc})
	case mensagens.SincSincronizado:
		out = append(out, Acontecimento{Metrica: MetricaIndisponivel, Referencia: ref, Resolve: true})
	}
	return out // DESATUALIZADO: nem dispara nem resolve a indisponibilidade
}

// instante escreve t para uma descrição: "as 10:05 UTC" no mesmo dia (UTC) de referencia, "28/12 às 15:48 UTC"
// noutro dia.
func instante(t, referencia time.Time) string {
	t, referencia = t.UTC(), referencia.UTC()
	if t.YearDay() == referencia.YearDay() && t.Year() == referencia.Year() {
		return "as " + t.Format("15:04") + " UTC"
	}
	return t.Format("02/01 às 15:04") + " UTC"
}

func deAnomalia(a mensagens.Anomalia) []Acontecimento {
	if a.FonteID == nil || *a.FonteID == "" {
		return nil
	}
	f := *a.FonteID
	titulo := fmt.Sprintf("Anomalia %s na fonte %s", a.Motivo, f)
	if f == fonteEscalas && a.Motivo == mensagens.MotivoFonteIndisponivel {
		titulo = "Escalas horárias indisponíveis"
	}
	return []Acontecimento{{Metrica: prefixoAnomalia + string(a.Motivo) + "." + f, Referencia: "FONTE:" + f,
		Titulo: titulo, Descricao: descricaoOu(a.Detalhe, string(a.Motivo))}}
}

// RegrasEvento devolve as regras EVENTO ativas que reagem ao acontecimento (mesma métrica; âmbito nulo ou igual
// à referência), pela ordem do identificador.
func RegrasEvento(regras map[string]acessobd.RegraAlerta, a Acontecimento) []acessobd.RegraAlerta {
	var out []acessobd.RegraAlerta
	for _, r := range regras {
		if r.Ativa && r.Tipo == acessobd.RegraEvento && r.Metrica == a.Metrica && (r.Ambito == nil || *r.Ambito == a.Referencia) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RegraID < out[j].RegraID })
	return out
}

// RegrasComMetrica devolve os identificadores das regras EVENTO com a métrica, ativas ou não: um acontecimento
// que resolve fecha também os alertas de uma regra entretanto desativada.
func RegrasComMetrica(regras map[string]acessobd.RegraAlerta, metrica string) []string {
	var out []string
	for id, r := range regras {
		if r.Tipo == acessobd.RegraEvento && r.Metrica == metrica {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// AvaliarLimiares avalia as regras LIMIAR ativas contra os indicadores de um ciclo. desde guarda, por chave, o
// instante em que a condição passou a verificar-se: é atualizado aqui (entra quando passa a verificar-se, sai
// quando deixa). Devolve as condições que se verificam há pelo menos duracao_s. Uma chave fora de desde depois
// da chamada é uma condição que não se verifica (alerta a resolver, se houver).
func AvaliarLimiares(regras map[string]acessobd.RegraAlerta, inds []mensagens.Indicador, desde map[Chave]time.Time, agora time.Time) []Disparo {
	verificadas := map[Chave]bool{}
	var out []Disparo
	ids := make([]string, 0, len(regras))
	for id := range regras {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := regras[id]
		if !r.Ativa || r.Tipo != acessobd.RegraLimiar || r.Operador == nil || r.Limiar == nil {
			continue
		}
		for _, ind := range inds {
			if ind.Nome != r.Metrica || (r.Ambito != nil && *r.Ambito != ind.Ambito) || !Compara(*r.Operador, ind.Valor, *r.Limiar) {
				continue
			}
			k := Chave{r.RegraID, ind.Ambito}
			verificadas[k] = true
			inicio, ok := desde[k]
			if !ok {
				inicio = agora
				desde[k] = agora
			}
			duracao := time.Duration(r.DuracaoS) * time.Second
			if agora.Sub(inicio) < duracao {
				continue
			}
			titulo := r.Nome
			if r.Ambito == nil {
				titulo += " (" + ind.Ambito + ")"
			}
			desc := fmt.Sprintf("%s em %s: %s%s (condição %s %s%s", ind.Nome, ind.Ambito, numero(ind.Valor), comUnidade(ind.Unidade),
				*r.Operador, numero(*r.Limiar), comUnidade(ind.Unidade))
			if duracao > 0 {
				desc += " durante " + duracao.String()
			}
			out = append(out, Disparo{Regra: r, Referencia: ind.Ambito, Titulo: titulo, Descricao: desc + ")"})
		}
	}
	for k := range desde {
		if !verificadas[k] {
			delete(desde, k)
		}
	}
	return out
}

// Compara aplica o operador de uma regra LIMIAR.
func Compara(operador string, valor, limiar float64) bool {
	switch operador {
	case ">":
		return valor > limiar
	case ">=":
		return valor >= limiar
	case "<":
		return valor < limiar
	case "<=":
		return valor <= limiar
	case "=":
		return valor == limiar
	}
	return false
}

// comUnidade junta a unidade a um valor numa descrição; "n" (contagem) não se escreve.
func comUnidade(u string) string {
	if u == "" || u == unidadeN {
		return ""
	}
	return " " + u
}

func descricaoOu(d, omissao string) string {
	if strings.TrimSpace(d) == "" {
		return omissao
	}
	return d
}

func nomeTipo(t mensagens.TipoEspaco) string {
	switch t {
	case mensagens.EspacoCais:
		return "cais"
	case mensagens.EspacoLugar:
		return "lugares"
	}
	return strings.ToLower(string(t))
}

// numero escreve um valor à portuguesa, com vírgula e no máximo 2 casas (92,5; 90; 66,67).
func numero(v float64) string {
	return strings.Replace(strconv.FormatFloat(arredondar(v), 'f', -1, 64), ".", ",", 1)
}
