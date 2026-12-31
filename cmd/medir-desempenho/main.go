// medir-desempenho mede o RNF01 com o sistema a correr no Compose (T37): envia eventos válidos ao C1 a uma taxa
// fixa, lê o mapa do Gestor em paralelo, segue eventos-validados e estado para saber quando cada evento chegou a
// cada etapa, recolhe o /metricas dos serviços e conta o que o C2 registou. Escreve o relatório em Markdown.
//
//	docker compose up -d --build        # sem o simulador
//	go run ./cmd/medir-desempenho --taxa 50 --duracao 5m --saida docs/desempenho.md
//
// Escreve nos 40 lugares (LUG001 a LUG040), alternando OCUPACAO e LIBERTACAO, por isso cada evento muda o estado.
// Não corras com o simulador ligado: ele mexe nos mesmos lugares e uma ocupação sobre um lugar já ocupado não
// publica estado.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/registo"
)

type opcoes struct {
	taxa            float64
	duracao         time.Duration
	leiturasPorSeg  float64
	saida           string
	urlC0, urlC1    string
	mysql           string
	espera          time.Duration
	janelaOrdenacao time.Duration
}

func main() {
	var o opcoes
	flag.Float64Var(&o.taxa, "taxa", 50, "eventos por segundo enviados ao C1")
	flag.DurationVar(&o.duracao, "duracao", 5*time.Minute, "duração da carga")
	flag.Float64Var(&o.leiturasPorSeg, "leituras", 5, "pedidos GET /api/estado por segundo")
	flag.StringVar(&o.saida, "saida", "", "ficheiro Markdown do relatório (vazio: só imprime)")
	flag.StringVar(&o.urlC0, "url-c0", "http://localhost:8080", "endereço do C0")
	flag.StringVar(&o.urlC1, "url-c1", "http://localhost:8081", "endereço do C1")
	flag.StringVar(&o.mysql, "mysql", "localhost:3306", "MySQL operacional (só leitura, com o root do .env)")
	flag.DurationVar(&o.espera, "espera", 10*time.Second, "espera mínima depois da carga, antes de contar")
	flag.DurationVar(&o.janelaOrdenacao, "janela-ordenacao", 2*time.Second, "JANELA_ORDENACAO do C1 (para o objetivo)")
	flag.Parse()
	if o.taxa <= 0 || o.duracao <= 0 || o.leiturasPorSeg <= 0 {
		fmt.Fprintln(os.Stderr, "--taxa, --duracao e --leituras têm de ser positivos")
		os.Exit(2)
	}
	config.CarregarEnv(".env")
	if err := medir(o); err != nil {
		fmt.Fprintln(os.Stderr, "medir-desempenho:", err)
		os.Exit(1)
	}
}

// instantes guarda, por evento, quando foi recebido pelo C1, publicado pelo C1 e publicado o estado pelo C2.
type instantes struct {
	mu        sync.Mutex
	recebido  map[string]time.Time
	publicado map[string]time.Time
	estado    map[string]time.Time
}

func (in *instantes) contagens() (validados, comEstado int) {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.publicado), len(in.estado)
}

func medir(o opcoes) error {
	if simuladorLigado() {
		fmt.Fprintln(os.Stderr, "aviso: o simulador está a correr; os números vão misturar a carga dele com a do medidor")
	}
	prefixo := fmt.Sprint("DES-", strconv.FormatInt(time.Now().Unix()%1679616, 36), "-")
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()

	cliente, err := entrarNoC0(o.urlC0)
	if err != nil {
		return err
	}
	estadoInicial, err := lerEstado(cliente, o.urlC0)
	if err != nil {
		return err
	}

	// Seguir os dois tópicos desde o fim, antes de enviar o primeiro evento.
	in := &instantes{recebido: map[string]time.Time{}, publicado: map[string]time.Time{}, estado: map[string]time.Time{}}
	kcfg := kafka.Config{Brokers: config.Lista("KAFKA_BROKERS", []string{"localhost:9094"}), Origem: "medir-desempenho", Utilizador: kafka.UtilizadorAdmin,
		Instancia: "medicao", Log: registo.Novo("medir-desempenho", "medicao", "warn")}
	cons, err := kafka.NovoConsumidor(kcfg, []string{mensagens.TopicoEventosValidados, mensagens.TopicoEstado}, kafka.DesdeOFim())
	if err != nil {
		return err
	}
	defer cons.Fechar()
	go cons.Executar(ctx, func(_ context.Context, m kafka.Mensagem) error {
		seguir(in, prefixo, m)
		return nil
	})

	fmt.Fprintf(os.Stderr, "carga: %.0f eventos/s durante %s (prefixo %s)\n", o.taxa, o.duracao, prefixo)
	inicio := time.Now()
	var leituras []time.Duration
	var errosLeitura int
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		leituras, errosLeitura = lerEmParalelo(cliente, o.urlC0, o.leiturasPorSeg, o.duracao)
	}()
	enviados, aceites, recusados := gerarCarga(o.urlC1, prefixo, o.taxa, o.duracao, estadoInicial)
	wg.Wait()
	taxaReal := float64(aceites) / time.Since(inicio).Seconds()

	// Esperar que o pipeline esvazie: pelo menos o tempo pedido, e enquanto as contagens ainda subirem (máx. 60 s).
	fmt.Fprintf(os.Stderr, "carga terminada: %d enviados, %d aceites; à espera do C1 e do C2\n", enviados, aceites)
	time.Sleep(o.espera)
	anterior := -1
	for limite := time.Now().Add(60 * time.Second); time.Now().Before(limite); time.Sleep(3 * time.Second) {
		v, e := in.contagens()
		if v+e == anterior || e >= aceites {
			break
		}
		anterior = v + e
	}
	cancelar()

	naBD, err := contarNaBD(o.mysql, prefixo)
	if err != nil {
		return err
	}
	r := Resultado{
		Ambiente: ambiente(o.janelaOrdenacao), Taxa: o.taxa, Duracao: o.duracao, TaxaReal: taxaReal,
		Enviados: enviados, Aceites: aceites, Recusados: recusados, NaBD: naBD,
		Leitura: resumir(leituras), ErrosLeitura: errosLeitura, Metricas: recolherMetricas(),
	}
	in.mu.Lock()
	var total, c1, c2 []time.Duration
	for id, rec := range in.recebido {
		pub, okPub := in.publicado[id]
		est, okEst := in.estado[id]
		if okPub {
			c1 = append(c1, pub.Sub(rec))
		}
		if okEst {
			total = append(total, est.Sub(rec))
		}
		if okPub && okEst {
			c2 = append(c2, est.Sub(pub))
		}
	}
	r.Validados, r.ComEstado = len(in.publicado), len(in.estado)
	in.mu.Unlock()
	r.Total, r.C1, r.C2 = resumir(total), resumir(c1), resumir(c2)

	md := Markdown(r)
	fmt.Println(md)
	if o.saida != "" {
		if err := os.WriteFile(o.saida, []byte(md), 0o644); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "relatório escrito em", o.saida)
	}
	return nil
}

// seguir regista os instantes dos eventos desta medição. Os instantes vêm dos envelopes (relógio dos contentores).
func seguir(in *instantes, prefixo string, m kafka.Mensagem) {
	switch m.Envelope.Tipo {
	case mensagens.TipoEventoValidado:
		var ev mensagens.EventoValidado
		if mensagens.Desembrulhar(m.Envelope, mensagens.TipoEventoValidado, &ev) != nil || !strings.HasPrefix(ev.EventoID, prefixo) {
			return
		}
		in.mu.Lock()
		in.recebido[ev.EventoID] = ev.RecebidoEm
		in.publicado[ev.EventoID] = m.Envelope.CriadoEm
		in.mu.Unlock()
	case mensagens.TipoEstadoEspaco:
		var e mensagens.EstadoEspacoMsg
		if mensagens.Desembrulhar(m.Envelope, mensagens.TipoEstadoEspaco, &e) != nil || e.UltimoEventoID == nil ||
			!strings.HasPrefix(*e.UltimoEventoID, prefixo) {
			return
		}
		in.mu.Lock()
		if _, ja := in.estado[*e.UltimoEventoID]; !ja { // a primeira publicação (o vigilante pode republicar)
			in.estado[*e.UltimoEventoID] = m.Envelope.CriadoEm
		}
		in.mu.Unlock()
	}
}

// gerarCarga envia um evento de cada vez, à taxa pedida, rodando pelos 40 lugares. Cada lugar alterna entre
// ocupado e livre a partir do estado em que estava, para todos os eventos mudarem o estado.
func gerarCarga(urlC1, prefixo string, taxa float64, duracao time.Duration, inicial map[string]mensagens.EstadoEspaco) (enviados, aceites, recusados int) {
	ocupado := map[string]bool{}
	for i := 1; i <= 40; i++ {
		id := fmt.Sprintf("LUG%03d", i)
		ocupado[id] = inicial[id] == mensagens.EspacoOcupado
	}
	cli := &http.Client{Timeout: 5 * time.Second}
	var nAceites, nRecusados atomic.Int64
	var wg sync.WaitGroup
	limite := make(chan struct{}, 32) // pedidos em voo
	intervalo := time.Duration(float64(time.Second) / taxa)
	fim := time.Now().Add(duracao)
	proximo := time.Now()
	for n := 0; time.Now().Before(fim); n++ {
		lugar := fmt.Sprintf("LUG%03d", n%40+1)
		tipo, estado := mensagens.EventoOcupacao, mensagens.EspacoOcupado
		if ocupado[lugar] {
			tipo, estado = mensagens.EventoLibertacao, mensagens.EspacoLivre
		}
		ocupado[lugar] = !ocupado[lugar]
		ev := map[string]any{"evento_id": fmt.Sprint(prefixo, n), "fonte_id": "SENSOR-" + lugar, "espaco_id": lugar,
			"viatura_id": nil, "tipo_evento": tipo, "estado": estado, "timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}
		corpo, _ := json.Marshal(ev)
		limite <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-limite; wg.Done() }()
			resp, err := cli.Post(urlC1+"/eventos", "application/json", bytes.NewReader(corpo))
			if err != nil {
				nRecusados.Add(1)
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusAccepted {
				nAceites.Add(1)
			} else {
				nRecusados.Add(1)
			}
		}()
		enviados++
		proximo = proximo.Add(intervalo)
		time.Sleep(time.Until(proximo))
	}
	wg.Wait()
	return enviados, int(nAceites.Load()), int(nRecusados.Load())
}

// lerEmParalelo faz GET /api/estado à taxa pedida e mede cada pedido.
func lerEmParalelo(cli *http.Client, urlC0 string, porSeg float64, duracao time.Duration) ([]time.Duration, int) {
	var amostras []time.Duration
	erros := 0
	t := time.NewTicker(time.Duration(float64(time.Second) / porSeg))
	defer t.Stop()
	for fim := time.Now().Add(duracao); time.Now().Before(fim); <-t.C {
		inicio := time.Now()
		resp, err := cli.Get(urlC0 + "/api/estado")
		if err != nil {
			erros++
			continue
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			erros++
			continue
		}
		amostras = append(amostras, time.Since(inicio))
	}
	return amostras, erros
}

func entrarNoC0(urlC0 string) (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	cli := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	corpo, _ := json.Marshal(map[string]string{"utilizador": config.Texto("GESTOR_UTILIZADOR", "gestor"),
		"palavra_passe": config.Texto("GESTOR_PALAVRA_PASSE", "")})
	resp, err := cli.Post(urlC0+"/api/sessao", "application/json", bytes.NewReader(corpo))
	if err != nil {
		return nil, fmt.Errorf("login no C0: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("login no C0: %d %s", resp.StatusCode, b)
	}
	return cli, nil
}

func lerEstado(cli *http.Client, urlC0 string) (map[string]mensagens.EstadoEspaco, error) {
	resp, err := cli.Get(urlC0 + "/api/estado")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var e struct {
		Espacos []mensagens.EstadoEspacoMsg `json:"espacos"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		return nil, fmt.Errorf("GET /api/estado: %w", err)
	}
	out := map[string]mensagens.EstadoEspaco{}
	for _, s := range e.Espacos {
		out[s.EspacoID] = s.Estado
	}
	return out, nil
}

// contarNaBD conta as linhas da medição em evento_processado, numa ligação só de leitura.
func contarNaBD(endereco, prefixo string) (int, error) {
	senha := config.Texto("MYSQL_ROOT_PASSWORD", "")
	if senha == "" {
		return 0, errors.New("MYSQL_ROOT_PASSWORD não está no .env")
	}
	db, err := sql.Open("mysql", fmt.Sprintf("root:%s@tcp(%s)/?parseTime=true&loc=UTC&transaction_read_only=1", senha, endereco))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var n int
	err = db.QueryRow("SELECT COUNT(*) FROM estado_virtual.evento_processado WHERE evento_id LIKE ?", prefixo+"%").Scan(&n)
	return n, err
}

// recolherMetricas lê o /metricas de cada instância do C0, C1, C2 e C9 por dentro do contentor (a porta 8000 não
// está publicada).
func recolherMetricas() map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, svc := range []string{"c0-gateway", "c1-aquisicao", "c2-estado-virtual", "c9-acesso-dados"} {
		for i := 1; ; i++ {
			saida, err := exec.Command("docker", "compose", "exec", "-T", "--index", strconv.Itoa(i), svc,
				"wget", "-qO-", "http://localhost:8000/metricas").Output()
			if err != nil {
				break
			}
			var m map[string]any
			if json.Unmarshal(saida, &m) == nil {
				out[fmt.Sprintf("%s-%d", svc, i)] = m
			}
		}
	}
	return out
}

func simuladorLigado() bool {
	saida, err := exec.Command("docker", "compose", "ps", "-q", "simulador").Output()
	return err == nil && len(bytes.TrimSpace(saida)) > 0
}

// ambiente descreve a máquina e o Docker.
func ambiente(janela time.Duration) Ambiente {
	a := Ambiente{Data: time.Now(), SistemaOperativo: runtime.GOOS + "/" + runtime.GOARCH, CPUsAnfitriao: runtime.NumCPU(),
		JanelaOrdenacao: janela}
	if saida, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}|{{.NCPU}}|{{.MemTotal}}").Output(); err == nil {
		p := strings.Split(strings.TrimSpace(string(saida)), "|")
		if len(p) == 3 {
			mem, _ := strconv.ParseInt(p[2], 10, 64)
			a.Docker = fmt.Sprintf("%s, VM com %s CPU e %.1f GiB", p[0], p[1], float64(mem)/(1<<30))
		}
	}
	if saida, err := exec.Command("docker", "compose", "ps", "-q", "c9-acesso-dados").Output(); err == nil {
		a.ReplicasC9 = len(strings.Fields(string(saida)))
	}
	return a
}
