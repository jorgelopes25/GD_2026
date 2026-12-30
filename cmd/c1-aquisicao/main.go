// c1-aquisicao recebe eventos das fontes (HTTP e UDP), valida-os, deduplica-os, ordena-os e publica-os no Kafka.
// A cadeia é receber → validar → pseudonimizar → deduplicar → ordenar → publicar. O viatura_id em claro não passa
// do pseudonimizador (RNF05): sem SEGREDO_PSEUDONIMIZACAO com 32 ou mais caracteres, o serviço não arranca.
//
//	PORTA_SAUDE=8001 go run ./cmd/c1-aquisicao
//	curl -si -X POST localhost:8081/eventos -d '{"evento_id":"EVT001",...}'
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/privacidade"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c1-aquisicao", correr)
}

// correr liga a receção, a cadeia e o produtor, e espera pelo fim do contexto para parar por ordem.
func correr(ctx context.Context, b *servico.Base) error {
	portaHTTP := config.Inteiro("PORTA_HTTP", 8081)
	portaUDP := config.Inteiro("PORTA_UDP", 9000)
	tamanhoMax := config.Inteiro("TAMANHO_MAX_BYTES", 8192)
	capacidade := config.Inteiro("CAPACIDADE_CANAL", 10000)
	portaZig := config.Inteiro("PORTA_UDP_ZIGSIM", 9001)
	if tamanhoMax < 1 || capacidade < 1 {
		return fmt.Errorf("TAMANHO_MAX_BYTES e CAPACIDADE_CANAL têm de ser positivos")
	}
	segredo := config.Texto("SEGREDO_PSEUDONIMIZACAO", "")
	if err := privacidade.ValidarSegredo(segredo); err != nil {
		return err
	}
	if strings.HasPrefix(segredo, "mudar-isto") {
		b.Log.Warn("SEGREDO_PSEUDONIMIZACAO é o valor de exemplo: quem o conhecer consegue ligar pseudónimos a viaturas")
	}

	kcfg := kafka.Config{
		Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio,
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

	// Inventário: carrega o tópico configuracao até ao fim, depois continua a seguir as alterações.
	inventario := NovoInventario()
	carga, cancelarCarga := context.WithTimeout(ctx, 60*time.Second)
	posicoes, err := kafka.CarregarAteAoFim(carga, kcfg, []string{mensagens.TopicoConfiguracao}, func(m kafka.Mensagem) error {
		if err := inventario.AplicarEnvelope(m.Envelope); err != nil {
			b.Log.Warn("elemento de configuração ignorado", "posicao", m.Posicao, "erro", err)
		}
		return nil
	})
	cancelarCarga()
	if err != nil {
		return fmt.Errorf("carregar o inventário: %w", err)
	}
	if fontes, espacos := inventario.Tamanho(); fontes == 0 {
		b.Log.Warn("inventário vazio: todas as fontes serão desconhecidas", "espacos", espacos)
	}
	seguidor, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoConfiguracao}, kafka.ComPosicoes(posicoes))
	if err != nil {
		return err
	}
	defer seguidor.Fechar()
	go func() {
		err := seguidor.Executar(ctx, func(_ context.Context, m kafka.Mensagem) error {
			if err := inventario.AplicarEnvelope(m.Envelope); err != nil {
				b.Log.Warn("alteração de configuração ignorada", "posicao", m.Posicao, "erro", err)
			}
			return nil
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			b.Log.Error("seguimento do inventário parou", "erro", err)
		}
	}()

	validacao := ConfigValidacao{
		ToleranciaFuturo: config.Duracao("TOLERANCIA_FUTURO", 2*time.Second),
		IdadeMaxima:      config.Duracao("IDADE_MAXIMA", 24*time.Hour),
		Rel:              b.Relogio,
	}
	entrada := make(chan Item, capacidade)
	rececao := novaRececao(entrada, tamanhoMax, b.Relogio, b.Metricas, b.Log)
	poligono, err := lerGeofence(config.Texto("FICHEIRO_GEOFENCE", "dados/geofence.json"))
	if err != nil {
		return err
	}
	publicador := novoPublicador(prod, b.Metricas, b.Log)
	ttlDedup := config.Duracao("TTL_DEDUP", 10*time.Minute)
	maxDedup := config.Inteiro("MAX_DEDUP", 200000)
	janelaOrdenacao := config.Duracao("JANELA_ORDENACAO", 2*time.Second)
	cadeia := novaCadeia(entrada, capacidade, b.Log, publicador,
		&Validador{Inventario: inventario, Config: validacao, Reg: b.Metricas},
		&Pseudonimizador{Segredo: []byte(segredo)},
		NovoDeduplicador(ttlDedup, maxDedup, b.Relogio, b.Metricas, b.Log),
		NovoOrdenador(janelaOrdenacao, b.Relogio, b.Log),
	)

	// Consultor de Escalas Horárias (em background).
	urlEscalas := config.Texto("URL_ESCALAS", "http://localhost:8090/escalas")
	periodoEscalas := config.Duracao("PERIODO_ESCALAS", 30*time.Second)
	janelaEscalas := config.Duracao("JANELA_ESCALAS", 24*time.Hour)
	timeoutEscalas := config.Duracao("TIMEOUT_ESCALAS", 5*time.Second)
	consultorEscalas := NovoConsultorEscalas(urlEscalas, periodoEscalas, janelaEscalas, timeoutEscalas, b.Relogio, prod, []byte(segredo), b.Metricas, b.Log)
	go consultorEscalas.Executar(ctx)
	// A cadeia não usa o contexto de paragem: esvazia-se sozinha. Só é cancelada se passar o prazo.
	ctxCadeia, cancelarCadeia := context.WithCancel(context.Background())
	defer cancelarCadeia()
	feita := cadeia.Executar(ctxCadeia)

	ouvinteHTTP, err := net.Listen("tcp", fmt.Sprintf(":%d", portaHTTP))
	if err != nil {
		return fmt.Errorf("escutar HTTP na porta %d: %w", portaHTTP, err)
	}
	servidor := &http.Server{Handler: rececao.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go servidor.Serve(ouvinteHTTP)

	conexaoUDP, err := net.ListenPacket("udp", fmt.Sprintf(":%d", portaUDP))
	if err != nil {
		servidor.Close()
		return fmt.Errorf("escutar UDP na porta %d: %w", portaUDP, err)
	}
	udpFechado := make(chan struct{})
	go func() {
		rececao.OuvirUDP(conexaoUDP)
		close(udpFechado)
	}()

	conexaoZig, err := net.ListenPacket("udp", fmt.Sprintf(":%d", portaZig))
	if err != nil {
		conexaoUDP.Close()
		servidor.Close()
		return fmt.Errorf("escutar ZIG SIM na porta %d: %w", portaZig, err)
	}
	zig := novoZigSIM(conexaoZig, rececao, inventario, poligono, cadeia.anomalias, tamanhoMax)
	zigFechado := make(chan struct{})
	go func() {
		zig.ouvir(b.Relogio)
		close(zigFechado)
	}()

	b.MarcarPronto()
	<-ctx.Done()

	// Paragem: primeiro deixa de entrar material, depois esvazia a cadeia.
	b.Log.Info("a parar a receção")
	fim, cancelarFim := context.WithTimeout(context.Background(), tempoDeParagem)
	servidor.Shutdown(fim)
	cancelarFim()
	conexaoUDP.Close()
	conexaoZig.Close()
	<-udpFechado
	<-zigFechado // antes de fechar a receção: o ZIG SIM também a alimenta e escreve anomalias
	rececao.Fechar()

	select {
	case <-feita:
	case <-time.After(tempoDeParagem):
		b.Log.Warn("canais não esvaziaram a tempo; a abortar a publicação em curso")
		cancelarCadeia()
		<-feita
	}
	return nil
}
