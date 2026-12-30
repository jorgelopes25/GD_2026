// c0-gateway é a porta de entrada do Gestor: serve a aplicação web, a API REST e o stream SSE, e leva os comandos
// aos serviços pelo Kafka (internal/gestor). Sessões, utilizadores e auditoria ficam no C9 (internal/acessobd).
//
//	GESTOR_PALAVRA_PASSE=... PORTA_SAUDE=8000 PORTA_HTTP=8080 go run ./cmd/c0-gateway
//	curl -si localhost:8080/api/estado | head -1     # 401
//
// SEM_AUTENTICACAO=1 (só desenvolvimento) deixa tudo passar como GESTOR, sem sessões no C9.
//
// O modelo de leitura (projecoes.go) consome os tópicos de resultado, responde às rotas GET a partir da memória,
// guarda uma cópia no C9 (persistencia_projecoes.go) e envia as alterações por SSE. O C0 é uma única instância.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

func main() {
	servico.Executar("c0-gateway", correr)
}

func correr(ctx context.Context, b *servico.Base) error {
	portaHTTP := config.Inteiro("PORTA_HTTP", 8080)
	timeout := config.Duracao("TIMEOUT_COMANDO", 5*time.Second)
	semAutenticacao := config.Booleano("SEM_AUTENTICACAO", false)
	inatividade := config.Duracao("SESSAO_INATIVIDADE", 15*time.Minute)
	usarTLS := config.Booleano("TLS", false)

	kcfg := kafka.Config{
		Brokers: b.Cfg.KafkaBrokers, Origem: b.Cfg.Servico, Instancia: b.Cfg.Instancia, Log: b.Log, Relogio: b.Relogio,
	}
	cliente, err := gestor.NovoCliente(kcfg)
	if err != nil {
		return err
	}
	defer cliente.Fechar()

	// O C9 serve a autenticação e a cópia persistente das projeções. Com SEM_AUTENTICACAO o C0 arranca mesmo
	// sem C9: as projeções ficam só em memória e a persistência vai tentando.
	bd, err := acessobd.Novo(kcfg)
	if err != nil {
		return err
	}
	defer bd.Fechar()

	modelo, partes, err := prepararModeloLeitura(ctx, kcfg, bd, b)
	if err != nil {
		return err
	}

	deps := &Dependencias{
		Comandos:          cliente,
		Projecoes:         modelo.proj,
		Difusor:           modelo.difusor,
		Relogio:           b.Relogio,
		Log:               b.Log,
		TimeoutComando:    timeout,
		TimeoutExportacao: config.Duracao("TIMEOUT_EXPORTACAO", 60*time.Second),
		DirExportacoes:    config.Texto("DIR_EXPORTACOES", filepath.Join(os.TempDir(), "twinpark-exportacoes")),
		TLS:               usarTLS,
		Metricas:          b.Metricas,
	}

	if semAutenticacao {
		b.Log.Warn("autenticação desligada (SEM_AUTENTICACAO): só para desenvolvimento")
	} else {
		utilizador := config.Texto("GESTOR_UTILIZADOR", "gestor")
		arranque, cancelar := context.WithTimeout(ctx, 15*time.Second)
		criado, err := CriarUtilizadorInicial(arranque, bd, utilizador, config.Texto("GESTOR_PALAVRA_PASSE", ""), custoBcrypt)
		cancelar()
		if err != nil {
			return err
		}
		if criado {
			b.Log.Info("utilizador inicial criado", "utilizador", utilizador, "papel", papelGestor)
		}

		deps.Sessoes = NovasSessoes(bd, b.Relogio, inatividade)
		deps.Autenticador, err = NovoAutenticador(bd, deps.Sessoes, b.Relogio, custoBcrypt)
		if err != nil {
			return err
		}
		deps.Comandos = &comandosAuditados{proximo: cliente, bd: bd, rel: b.Relogio, log: b.Log}
	}

	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", portaHTTP))
	if err != nil {
		return fmt.Errorf("escutar HTTP na porta %d: %w", portaHTTP, err)
	}
	servidor := &http.Server{Handler: novoRouter(deps), ReadHeaderTimeout: 5 * time.Second}
	if usarTLS {
		servidor.TLSConfig, err = configTLS(config.Texto("TLS_CERT", ""), config.Texto("TLS_CHAVE", ""), b.Relogio.Agora())
		if err != nil {
			ouvinte.Close()
			return err
		}
		go servidor.ServeTLS(ouvinte, "", "")
		b.Log.Info("HTTPS ligado", "porta", portaHTTP)
	} else {
		go servidor.Serve(ouvinte)
	}

	b.MarcarPronto()
	errPartes := servico.CorrerPartes(ctx, partes)

	fim, cancelarFim := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelarFim()
	if err := servidor.Shutdown(fim); err != nil && errPartes == nil {
		return err
	}
	return errPartes
}

// prepararModeloLeitura carrega as projeções do C9 (ou começa do zero, se o C9 não responder) e prepara as
// partes que as mantêm: o consumidor dos tópicos de resultado, a persistência em lote e a limpeza horária.
func prepararModeloLeitura(ctx context.Context, kcfg kafka.Config, bd AcessoDados, b *servico.Base) (*ModeloLeitura, map[string]func(context.Context) error, error) {
	proj := NovasProjecoes()
	carga, cancelar := context.WithTimeout(ctx, 15*time.Second)
	pos, n, err := CarregarDoC9(carga, bd, proj)
	cancelar()
	if err != nil {
		b.Log.Warn("projeções não carregadas do C9; a reler os tópicos desde o início", "erro", err)
		proj, pos = NovasProjecoes(), map[string]map[int32]int64{}
	} else {
		b.Log.Info("projeções carregadas do C9", "itens", n, "espacos", proj.Quantos(projEspaco), "desde_o_inicio", len(pos) == 0)
	}
	ml := &ModeloLeitura{proj: proj, pers: NovaPersistencia(bd, b.Relogio, b.Log, b.Metricas), difusor: NovoDifusor(),
		rel: b.Relogio, log: b.Log.With("parte", "projecoes"), ignoradas: b.Metricas.Contador("mensagens_sem_projecao")}
	cons, err := kafka.NovoConsumidor(kcfg, topicosProjecao, kafka.ComPosicoes(pos))
	if err != nil {
		return nil, nil, err
	}
	partes := map[string]func(context.Context) error{
		"projecoes": func(ctx context.Context) error {
			defer cons.Fechar()
			return cons.Executar(ctx, ml.Tratar)
		},
		"persistencia": ml.pers.Executar,
		"limpeza":      ml.ExecutarLimpeza,
	}
	return ml, partes, nil
}
