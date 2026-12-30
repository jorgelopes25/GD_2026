// c6-gestao-indicadores regista as anomalias, calcula os indicadores, avalia as regras de alerta e trata as
// exportações. Cada parte corre na sua goroutine.
//
// Indicadores (T31): a cada PERIODO_INDICADORES (60s) calcula a utilização na JANELA_INDICADORES (60m) que
// termina agora e compara-a com a janela anterior; grava o lote no C9 e publica cada valor em indicadores.
//
// Alertas (T32): regras versionadas no C9 (indicadores.regra_alerta). As LIMIAR avaliam-se no fim de cada ciclo
// de indicadores; as EVENTO, ao chegar a mensagem (alocacoes, previsoes, estado, anomalias, escalas). Só há um
// alerta aberto por (regra, referência); cada mudança grava-se no C9 e publica-se em alertas. Uma parte que falhe termina o serviço, e o Compose reinicia-o.
//
// Exportação (T34): ficheiros CSV e JSON em DIR_EXPORTACOES, com auditoria, e o prazo de conservação
// (PRAZO_CONSERVACAO_DIAS), depois do qual se apagam os identificadores de viatura e os ficheiros.
//
//	PORTA_SAUDE=8006 go run ./cmd/c6-gestao-indicadores
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c6-gestao-indicadores", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	kcfg := kafka.Config{Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio}
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	periodo := config.Duracao("PERIODO_INDICADORES", 60*time.Second)
	duracao := config.Duracao("JANELA_INDICADORES", 60*time.Minute)
	if periodo <= 0 || duracao <= 0 || duracao < periodo {
		return fmt.Errorf("PERIODO_INDICADORES (%s) e JANELA_INDICADORES (%s) têm de ser positivos, com a janela ≥ período", periodo, duracao)
	}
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

	// A janela reconstrói-se dos tópicos: a topologia inteira, e os outros desde duas janelas atrás (a janela
	// atual e a anterior, para a comparação). Só depois de ler até ao fim é que o cálculo arranca, para não
	// gravar indicadores feitos com metade dos dados.
	janela := NovaJanela()
	tratar := func(m kafka.Mensagem) error {
		if err := janela.Aplicar(m.Topico, m.Envelope); err != nil {
			b.Log.Warn("mensagem ignorada nos indicadores", "topico", m.Topico, "posicao", m.Posicao, "erro", err)
		}
		return nil
	}
	carga, cancelarCarga := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelarCarga()
	posConfig, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao}, tratar)
	if err != nil {
		return fmt.Errorf("carregar configuracao: %w", err)
	}
	fontes := []string{mensagens.TopicoEstado, mensagens.TopicoEventosValidados, mensagens.TopicoAlocacoes, mensagens.TopicoAnomalias}
	desde := b.Relogio.Agora().Add(-2 * duracao)
	posFontes, err := kafka.CarregarDesdeInstante(carga, kcfg, fontes, desde, tratar)
	if err != nil {
		return fmt.Errorf("reconstruir a janela desde %s: %w", desde.UTC().Format(time.RFC3339), err)
	}
	cancelarCarga()
	seguirConfig, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(posConfig))
	if err != nil {
		return err
	}
	defer seguirConfig.Fechar()
	seguirFontes, err := kafka.NovoConsumidor(kcfg, fontes, kafka.ComPosicoes(posFontes))
	if err != nil {
		return err
	}
	defer seguirFontes.Fechar()
	calculador := NovoCalculador(janela, bd, prod, b.Relogio, b.Log, b.Metricas, periodo, duracao)
	tratarSeguido := func(_ context.Context, m kafka.Mensagem) error { return tratar(m) }

	// Alertas (T32): regras e alertas abertos do C9; regras LIMIAR no fim de cada ciclo de indicadores, regras
	// EVENTO a partir de um grupo próprio (um grupo novo começa no fim dos tópicos).
	alertas := NovosAlertas(bd, prod, b.Relogio, b.Log, b.Metricas)
	if err := alertas.Carregar(ctx); err != nil {
		return err
	}
	calculador.aoCalcular = alertas.AvaliarIndicadores
	acontecimentos, err := kafka.NovoConsumidor(kcfg, topicosAlertas, kafka.ComGrupo(grupoAlertas), kafka.DesdeOFim())
	if err != nil {
		return err
	}
	defer acontecimentos.Fechar()

	registo := NovoRegistoAnomalias(bd, b.Log, b.Metricas)
	anomalias, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoAnomalias}, kafka.ComGrupo(grupoAnomalias))
	if err != nil {
		return err
	}
	defer anomalias.Fechar()

	dir := config.Texto("DIR_EXPORTACOES", filepath.Join(os.TempDir(), "twinpark-exportacoes"))
	maxLinhas := config.Inteiro("MAX_LINHAS_EXPORTACAO", 500000)
	dias := config.Inteiro("PRAZO_CONSERVACAO_DIAS", 30)
	periodoConservacao := config.Duracao("PERIODO_CONSERVACAO", 24*time.Hour)
	if maxLinhas < 1 || dias < 1 || periodoConservacao <= 0 {
		return fmt.Errorf("MAX_LINHAS_EXPORTACAO, PRAZO_CONSERVACAO_DIAS e PERIODO_CONSERVACAO têm de ser positivos")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("criar DIR_EXPORTACOES: %w", err)
	}
	// O prazo é menor do que o TIMEOUT_EXPORTACAO do C0, para o Gestor receber a explicação em vez de um 504.
	exportador := NovoExportador(bd, b.Relogio, b.Log, b.Metricas, dir, maxLinhas, 50*time.Second)
	conservacao := &Conservacao{bd: bd, rel: b.Relogio, log: b.Log, dir: dir, dias: dias, periodo: periodoConservacao}
	comandos := &Comandos{bd: bd, alertas: alertas, exportador: exportador, log: b.Log}

	d := janela.Copia()
	b.Log.Info("C6 pronto", "espacos", len(d.Espacos), "periodo", periodo.String(), "janela", duracao.String(),
		"entradas", len(d.Entradas), "atribuicoes", len(d.Atribuicoes), "anomalias", len(d.Anomalias))
	b.MarcarPronto()
	return servico.CorrerPartes(ctx, map[string]func(context.Context) error{
		"anomalias":    func(ctx context.Context) error { return anomalias.Executar(ctx, registo.Tratar) },
		"configuracao": func(ctx context.Context) error { return seguirConfig.Executar(ctx, tratarSeguido) },
		"janela":       func(ctx context.Context) error { return seguirFontes.Executar(ctx, tratarSeguido) },
		"indicadores":  calculador.Executar,
		"conservacao":  conservacao.Executar,
		"alertas":      func(ctx context.Context) error { return acontecimentos.Executar(ctx, alertas.Tratar) },
		"comandos": func(ctx context.Context) error {
			return gestor.ServirPrefixos(ctx, kcfg, grupoComandos, prefixosComandos, comandos.tratadores())
		},
	})
}
