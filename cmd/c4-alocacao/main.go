// c4-alocacao atribui a cada chegada prevista um cais compatível e livre (P4: O2.1.2.c, O2.1.2.d). As regras de
// escolha estão em internal/alocacao, em funções puras, para o C7 simular com as mesmas regras.
//
// Memória:
//   - topologia: configuracao lido até ao fim e seguido depois (fechar um cais conta no ciclo seguinte, RNF09);
//   - ocupação: estado.obter_espacos no C9 e depois o tópico estado (desde um pouco antes da leitura, para não
//     perder nada entre as duas; reaplicar um estado repetido não muda nada);
//   - escalas: alocacao.listar_escalas (últimas 2 h) e depois o tópico escalas com o grupo c4-alocacao, gravando
//     cada escala no C9 antes de a usar;
//   - atribuições em vigor (PROPOSTA, ATIVA, EM_CURSO): alocacao.listar_atribuicoes.
//
// A cada PERIODO_ALOCACAO (15 s), cada escala com chegada em [agora, agora+HORIZONTE_ALOCACAO] (30m; na demo
// 10m) e sem atribuição em vigor recebe um cais (ATRIBUICAO) ou um aviso SEM_ESPACO (uma vez por serviço).
//
// T27: as mudanças de estado iniciam (EM_CURSO) e terminam (TERMINADA) as atribuições; o ciclo termina as reservas
// cujo prazo passou com a viatura ainda no cais, deteta conflitos para as chegadas em HORIZONTE_CONFLITO (5m) e
// propõe outro cais; o Gestor confirma ou rejeita com alocacao.confirmar_realocacao e alocacao.rejeitar_realocacao
// (grupo c4-alocacao-comandos).
//
// T28: com SINALIZACAO_ATIVA=true, o estado de cada painel de cais (LIVRE, ATRIBUIDO, OCUPADO, ALERTA) é gravado no
// C9 e publicado em comandos-atuacao (outbox, republicado no arranque e a cada 30 s); as confirmações do C8 chegam
// por confirmacoes-atuacao (grupo c4-alocacao-confirmacoes). VALIDADE_COMANDO (60s) é a validade de cada comando.
//
//	PORTA_SAUDE=8004 HORIZONTE_ALOCACAO=10m go run ./cmd/c4-alocacao
package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// grupoEscalas é o grupo de consumidores do tópico escalas.
const grupoEscalas = "c4-alocacao"

// janelaEscalas: no arranque, lêem-se do C9 as escalas com chegada desde há tanto tempo.
const janelaEscalas = 2 * time.Hour

// recuoEstado: o consumidor do estado começa este tempo antes da fotografia do C9.
const recuoEstado = time.Minute

func main() {
	servico.Executar("c4-alocacao", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	periodo := config.Duracao("PERIODO_ALOCACAO", 15*time.Second)
	horizonte := config.Duracao("HORIZONTE_ALOCACAO", 30*time.Minute)
	horizonteConflito := config.Duracao("HORIZONTE_CONFLITO", 5*time.Minute)
	sinalizacaoAtiva := config.Booleano("SINALIZACAO_ATIVA", false)
	validadeComando := config.Duracao("VALIDADE_COMANDO", 60*time.Second)
	if periodo <= 0 || horizonte <= 0 || horizonteConflito <= 0 || validadeComando < time.Second {
		return fmt.Errorf("PERIODO_ALOCACAO, HORIZONTE_ALOCACAO, HORIZONTE_CONFLITO e VALIDADE_COMANDO têm de ser positivos")
	}

	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	ligacao, cancelar := context.WithTimeout(ctx, 10*time.Second)
	err = prod.Ligar(ligacao)
	cancelar()
	if err != nil {
		return err
	}
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	mem := NovaMemoria()
	alocador := NovoAlocador(mem, bd, prod, b.Relogio, b.Log, b.Metricas, horizonte)
	alocador.horizonteConflito = horizonteConflito
	partes := map[string]func(context.Context) error{}
	avisar := func(m kafka.Mensagem, err error) {
		if err != nil {
			b.Log.Warn("mensagem ignorada", "topico", m.Topico, "posicao", m.Posicao, "erro", err)
		}
	}

	// Topologia.
	carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
	pos, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao},
		func(m kafka.Mensagem) error { avisar(m, mem.AplicarConfiguracao(m.Envelope)); return nil })
	cancelarCarga()
	if err != nil {
		return fmt.Errorf("carregar configuracao: %w", err)
	}
	consConfig, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(pos))
	if err != nil {
		return err
	}
	defer consConfig.Fechar()
	partes["configuracao"] = func(ctx context.Context) error {
		return consConfig.Executar(ctx, func(_ context.Context, m kafka.Mensagem) error {
			avisar(m, mem.AplicarConfiguracao(m.Envelope))
			return nil
		})
	}

	// Ocupação: o consumidor fica criado antes da fotografia do C9.
	consEstado, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoEstado}, kafka.DesdeInstante(b.Relogio.Agora().Add(-recuoEstado)))
	if err != nil {
		return err
	}
	defer consEstado.Fechar()
	var estados []mensagens.EstadoEspacoMsg
	if err := repetir(ctx, b.Log, b.Relogio, "estado.obter_espacos", func(ctx context.Context) error {
		return bd.Executar(ctx, "estado.obter_espacos", "estado", map[string]any{}, &estados)
	}); err != nil {
		return err
	}
	mem.CarregarEstados(estados)
	partes["estado"] = func(ctx context.Context) error {
		// Cada mudança de estado pode iniciar ou terminar uma atribuição; uma falha do C9 repete a mensagem.
		return consEstado.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
			if _, _, err := estadoDe(m.Envelope); err != nil {
				avisar(m, err)
				return kafka.ErrDescartar
			}
			return alocador.ReagirEstado(ctx, m.Envelope)
		})
	}

	// Escalas: as do C9 e depois o tópico com grupo.
	var escalas []mensagens.Escala
	if err := repetir(ctx, b.Log, b.Relogio, "alocacao.listar_escalas", func(ctx context.Context) error {
		return bd.Executar(ctx, "alocacao.listar_escalas", chaveBD,
			acessobd.ListarEscalasParams{Desde: b.Relogio.Agora().Add(-janelaEscalas)}, &escalas)
	}); err != nil {
		return err
	}
	for _, e := range escalas {
		if err := mem.AplicarEscala(e); err != nil {
			b.Log.Warn("escala do C9 ignorada", "servico", e.ServicoID, "erro", err)
		}
	}
	consEscalas, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoEscalas}, kafka.ComGrupo(grupoEscalas))
	if err != nil {
		return err
	}
	defer consEscalas.Fechar()
	partes["escalas"] = func(ctx context.Context) error {
		return consEscalas.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
			return tratarEscala(ctx, bd, mem, m.Envelope)
		})
	}

	// Atribuições em vigor.
	var atribuicoes []mensagens.Atribuicao
	if err := repetir(ctx, b.Log, b.Relogio, "alocacao.listar_atribuicoes", func(ctx context.Context) error {
		return bd.Executar(ctx, "alocacao.listar_atribuicoes", chaveBD, acessobd.ListarAtribuicoesParams{
			Estados: []mensagens.EstadoAtribuicao{mensagens.AtribuicaoProposta, mensagens.AtribuicaoAtiva, mensagens.AtribuicaoEmCurso},
		}, &atribuicoes)
	}); err != nil {
		return err
	}
	for _, a := range atribuicoes {
		mem.GuardarAtribuicao(a)
	}

	// Sinalização (T28): o último comando de cada painel e os pendentes, antes do primeiro ciclo.
	if sinalizacaoAtiva {
		sin := NovaSinalizacao(bd, prod, b.Relogio, b.Log, b.Metricas, validadeComando)
		if err := repetir(ctx, b.Log, b.Relogio, "alocacao.listar_ultimos_comandos", sin.Arrancar); err != nil {
			return err
		}
		alocador.sinal = sin
		consConf, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfirmacoesAtuacao}, kafka.ComGrupo(grupoConfirmacoes))
		if err != nil {
			return err
		}
		defer consConf.Fechar()
		partes["confirmacoes"] = func(ctx context.Context) error {
			return consConf.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error { return sin.TratarConfirmacao(ctx, m.Envelope) })
		}
		partes["republicacao"] = sin.ExecutarRepublicacao
	}

	partes["atribuicao"] = func(ctx context.Context) error { return alocador.Executar(ctx, periodo) }
	partes["comandos"] = func(ctx context.Context) error {
		return gestor.Servir(ctx, kcfg, grupoComandos, prefixoComandos, alocador.tratadores())
	}

	nEsp, nEsc, nAtr := mem.Resumo()
	b.Log.Info("C4 pronto", "espacos", nEsp, "escalas", nEsc, "atribuicoes_em_vigor", nAtr,
		"periodo", periodo.String(), "horizonte", horizonte.String(), "horizonte_conflito", horizonteConflito.String(),
		"sinalizacao", sinalizacaoAtiva, "atuadores", len(mem.Atuadores()))
	b.MarcarPronto()
	return servico.CorrerPartes(ctx, partes)
}

// repetir chama f até resultar ou o contexto terminar (o C9 pode ainda estar a arrancar), com espera crescente
// até 10 s.
func repetir(ctx context.Context, log *slog.Logger, rel relogio.Relogio, nome string, f func(context.Context) error) error {
	espera := time.Second
	for {
		err := f(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Warn("arranque: pedido ao C9 falhou; a repetir", "operacao", nome, "erro", err, "espera", espera.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-rel.Apos(espera):
		}
		espera = min(espera*2, 10*time.Second)
	}
}
