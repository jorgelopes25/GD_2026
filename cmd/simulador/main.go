// simulador faz de "mundo físico" do Pentágono TwinPark: lê a topologia e um cenário, mantém um modelo próprio
// do terminal e envia ao C1 os eventos que os sensores e as cancelas produziriam, com falhas injetadas.
// Com a mesma semente, gera exatamente a mesma sequência de eventos. Serve também GET /escalas (T09) e GET /estado.
//
//	go run ./cmd/simulador                                   # HTTP para o C1, ao ritmo do relógio
//	go run ./cmd/simulador --transporte ficheiro --sem-espera --saida /tmp/a.jsonl
//
// Os dados são fictícios (dados/ e cenarios/).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/servico"
)

// inicioSemEspera é o T0 usado com --sem-espera quando não se passa --inicio: uma data fixa, para que duas
// gerações com a mesma semente sejam iguais byte a byte.
var inicioSemEspera = time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)

// Configuracao são as opções do simulador (flags, com variáveis de ambiente como omissão).
type Configuracao struct {
	Topologia    string
	Cenario      string
	Escala       string
	Duracao      time.Duration // 0: a duração do cenário
	Semente      uint64
	Inicio       time.Time
	Velocidade   float64
	Destino      string
	Transporte   string
	Saida        string
	SaidaResumo  string
	PortaEscalas int
	SemEspera    bool
}

// lerConfiguracao lê as flags. Devolve erro se algum valor não fizer sentido.
func lerConfiguracao(args []string) (Configuracao, error) {
	var c Configuracao
	var semente int
	var inicio string
	fs := flag.NewFlagSet("simulador", flag.ContinueOnError)
	fs.StringVar(&c.Topologia, "topologia", config.Texto("FICHEIRO_TOPOLOGIA", "dados/topologia_referencia.json"), "topologia (JSON)")
	fs.StringVar(&c.Cenario, "cenario", config.Texto("CENARIO", "cenarios/demo.json"), "cenário (JSON)")
	fs.StringVar(&c.Escala, "escala", config.Texto("FICHEIRO_ESCALA", ""), "escala CSV de um dia, em vez dos serviços do cenário")
	fs.DurationVar(&c.Duracao, "duracao", config.Duracao("DURACAO", 0), "duração da simulação (omissão: a do cenário; útil com --escala de um dia)")
	fs.IntVar(&semente, "semente", config.Inteiro("SEMENTE", 42), "semente do gerador")
	fs.StringVar(&inicio, "inicio", config.Texto("INICIO_SIMULACAO", ""), "T0 em RFC 3339 (omissão: instante de arranque; com --sem-espera, data fixa)")
	fs.Float64Var(&c.Velocidade, "velocidade", config.Real("VELOCIDADE", 1), "60 = 1 h simulada por minuto real")
	fs.StringVar(&c.Destino, "destino", config.Texto("URL_C1", "http://localhost:8081"), "URL base do C1")
	fs.StringVar(&c.Transporte, "transporte", config.Texto("TRANSPORTE", "http"), "http | udp | ficheiro")
	fs.StringVar(&c.Saida, "saida", config.Texto("FICHEIRO_SAIDA", "eventos.jsonl"), "ficheiro de saída (transporte ficheiro)")
	fs.StringVar(&c.SaidaResumo, "saida-resumo", config.Texto("SAIDA_RESUMO", "resumo_simulacao.json"), "resumo no fim da simulação")
	fs.IntVar(&c.PortaEscalas, "porta-escalas", config.Inteiro("PORTA_ESCALAS", 8090), "porta de GET /escalas e GET /estado")
	fs.BoolVar(&c.SemEspera, "sem-espera", false, "gera e envia tudo sem esperar pelo relógio (testes)")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if semente < 0 {
		return c, errors.New("semente tem de ser positiva ou zero")
	}
	c.Semente = uint64(semente)
	if inicio != "" {
		t, err := time.Parse(time.RFC3339, inicio)
		if err != nil {
			return c, fmt.Errorf("--inicio: RFC 3339 esperado: %w", err)
		}
		c.Inicio = t.UTC()
	}
	if c.Duracao < 0 {
		return c, errors.New("--duracao tem de ser positiva")
	}
	if c.Velocidade <= 0 {
		return c, errors.New("--velocidade tem de ser positiva")
	}
	switch c.Transporte {
	case "http", "udp":
		if c.Destino == "" {
			return c, errors.New("--destino vazio")
		}
	case "ficheiro":
	default:
		return c, fmt.Errorf("--transporte %q desconhecido (http, udp ou ficheiro)", c.Transporte)
	}
	return c, nil
}

func main() {
	cfg, err := lerConfiguracao(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "simulador:", err)
		os.Exit(2)
	}
	servico.Executar("simulador", func(ctx context.Context, b *servico.Base) error {
		return correr(ctx, b, cfg)
	})
}

// correr carrega os dados, gera o plano, abre o transporte e o servidor de escalas, e envia tudo.
func correr(ctx context.Context, b *servico.Base, cfg Configuracao) error {
	topo, err := dadosref.LerTopologia(cfg.Topologia)
	if err != nil {
		return err
	}
	cen, err := dadosref.LerCenario(cfg.Cenario)
	if err != nil {
		return err
	}
	if err := dadosref.ValidarCenario(topo, cen); err != nil {
		return fmt.Errorf("cenário %s: %w", cfg.Cenario, err)
	}
	var escala []dadosref.LinhaEscala
	if cfg.Escala != "" {
		linhas, err := dadosref.LerEscalaCSV(cfg.Escala)
		if err != nil {
			return err
		}
		if err := dadosref.ValidarEscala(topo, linhas); err != nil {
			return fmt.Errorf("escala %s: %w", cfg.Escala, err)
		}
		escala = linhas
		if escala == nil {
			escala = []dadosref.LinhaEscala{} // vazio, mas é uma escala: não usar os serviços do cenário
		}
	}

	if cfg.Duracao > 0 {
		cen.Duracao = dadosref.Duracao(cfg.Duracao)
	}

	t0 := cfg.Inicio
	if t0.IsZero() {
		t0 = b.Relogio.Agora().Truncate(time.Second)
		if cfg.SemEspera {
			t0 = inicioSemEspera
		}
	}

	rng := rand.New(rand.NewPCG(cfg.Semente, 0))
	plano, err := gerarPlano(Entradas{Topologia: topo, Cenario: cen, Escala: escala, T0: t0, Log: b.Log}, rng)
	if err != nil {
		return err
	}
	aplicarFalhas(plano, cen.Falhas, rng)

	var tr Transporte
	switch cfg.Transporte {
	case "http":
		tr = novoHTTP(cfg.Destino, b.Log)
	case "udp":
		if tr, err = novoUDP(cfg.Destino); err != nil {
			return err
		}
	case "ficheiro":
		if tr, err = novoFicheiro(cfg.Saida); err != nil {
			return err
		}
	}
	defer tr.Fechar()

	cont := NovosContadores()
	ouvinte, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.PortaEscalas))
	if err != nil {
		return fmt.Errorf("escutar na porta das escalas %d: %w", cfg.PortaEscalas, err)
	}
	se := novoServidorEscalas(plano, b.Relogio, b.Relogio.Agora(), cfg.Velocidade, cen.Falhas.EscalasIndisponivel, cont)
	servidor := &http.Server{Handler: novoMuxEscalas(se), ReadHeaderTimeout: 5 * time.Second}
	go servidor.Serve(ouvinte)
	defer servidor.Close()
	b.Log.Info("escalas e estado a escutar", "endereco", ouvinte.Addr().String())

	b.Log.Info("simulação a começar", "cenario", cen.Nome, "semente", cfg.Semente, "t0", t0,
		"fim", plano.Fim, "mensagens", len(plano.Mensagens), "transporte", cfg.Transporte,
		"velocidade", cfg.Velocidade, "sem_espera", cfg.SemEspera)
	b.MarcarPronto()

	if err := enviarTudo(ctx, plano, tr, b.Relogio, cfg.Velocidade, cfg.SemEspera, b.Log, cont); err != nil {
		return err
	}
	if err := tr.Fechar(); err != nil {
		return fmt.Errorf("fechar transporte: %w", err)
	}

	resumo := construirResumo(cfg, plano, cont)
	if err := escreverResumo(cfg.SaidaResumo, resumo); err != nil {
		return err
	}
	b.Log.Info("simulação terminada", "resumo", cfg.SaidaResumo, "mensagens", len(plano.Mensagens),
		"sem_espaco", len(plano.SemEspaco), "falhas", resumo.FalhasInjetadas)
	return nil
}

// Resumo é o que o simulador escreve no fim: a contagem de eventos, as falhas e o estado final esperado.
// O C2 deve chegar a este estado nos testes de integração (o estado é o do mundo, não o que o C2 recebeu).
type Resumo struct {
	Cenario           string              `json:"cenario"`
	Semente           uint64              `json:"semente"`
	Transporte        string              `json:"transporte"`
	T0                time.Time           `json:"t0"`
	Fim               time.Time           `json:"fim"`
	EventosPorTipo    map[string]int      `json:"eventos_por_tipo"`
	Heartbeats        int                 `json:"heartbeats"`
	FalhasInjetadas   map[string]int      `json:"falhas_injetadas"`
	ServicosSemEspaco []string            `json:"servicos_sem_espaco"`
	Envio             map[string]any      `json:"envio"`
	EstadoFinal       []EstadoEspacoFinal `json:"estado_final"`
}

// temFalha diz se a mensagem leva a falha indicada.
func temFalha(m Mensagem, falha string) bool {
	for _, f := range m.Falhas {
		if f == falha {
			return true
		}
	}
	return false
}

// construirResumo junta o plano e os contadores do envio.
func construirResumo(cfg Configuracao, p *Plano, cont *Contadores) Resumo {
	r := Resumo{Cenario: p.Cenario, Semente: cfg.Semente, Transporte: cfg.Transporte, T0: p.T0, Fim: p.Fim,
		EventosPorTipo: map[string]int{}, FalhasInjetadas: p.Falhas, ServicosSemEspaco: p.SemEspaco,
		Envio: cont.Instantaneo(), EstadoFinal: p.EstadoFinal()}
	if r.ServicosSemEspaco == nil {
		r.ServicosSemEspaco = []string{}
	}
	for _, m := range p.Mensagens {
		if m.Heartbeat {
			r.Heartbeats++
		}
		if !temFalha(m, falhaDuplicado) { // um duplicado é o mesmo evento: conta-se uma vez
			r.EventosPorTipo[string(m.Evento.TipoEvento)]++
		}
	}
	return r
}

// escreverResumo grava o resumo em JSON, com quebra de linha no fim.
func escreverResumo(caminho string, r Resumo) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("serializar resumo: %w", err)
	}
	if err := os.WriteFile(caminho, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("escrever resumo %s: %w", caminho, err)
	}
	return nil
}
