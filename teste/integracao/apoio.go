//go:build integracao

// Package integracao tem os testes ponta a ponta (T36): levantam o sistema completo com o Docker Compose e provam
// cada situação da Tabela 4.5, a recuperação do C2 e o cenário de demonstração.
//
// Corre-se com o script, que levanta e apaga o Compose:
//
//	make test-integracao                      # = bash scripts/test_integracao.sh
//	MANTER=1 bash scripts/test_integracao.sh  # deixa o Compose ligado no fim
//
// Com o Compose já ligado (pelo script, com MANTER=1), também se pode correr só um teste:
//
//	go test -tags=integracao -count=1 -run TestEventoValido ./teste/integracao/
//
// Este ficheiro tem os clientes que os testes usam: C1 (POST /eventos), C0 (API, como o Gestor), Kafka (só para
// publicar escalas, que não têm outra entrada sem o simulador), MySQL só de leitura e o próprio Compose.
package integracao

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Endereços no anfitrião (as portas publicadas no compose.yaml). Mudam-se por variáveis de ambiente.
var (
	urlC0         = obterEnv("URL_C0", "http://localhost:8080")
	urlC1         = obterEnv("URL_C1", "http://localhost:8081")
	kafkaBrokers  = obterEnv("KAFKA_BROKERS", "localhost:9094")
	mysqlEndereco = obterEnv("MYSQL_ENDERECO", "localhost:3306")
)

// ficheirosCompose são os ficheiros do Compose de teste, relativos à raiz do repositório. O segundo encurta o
// LIMIARES_SYNC e deixa reconstruir o C2 (ver compose.teste.yaml).
var ficheirosCompose = []string{"compose.yaml", "teste/integracao/compose.teste.yaml"}

// Ambiente é o que os testes partilham. É montado uma vez, no TestMain.
type Ambiente struct {
	raiz       string            // raiz do repositório
	env        map[string]string // valores do .env
	utilizador string            // Gestor com que os testes entram no C0
	http       *http.Client      // com o cookie de sessão do C0
	bd         *sql.DB           // MySQL operacional, só de leitura
	produtor   *kafka.Produtor
	execucao   string // marca desta execução, para os IDs não repetirem os de uma execução anterior
}

var amb *Ambiente

// contadorIDs numera os IDs de uma execução.
var contadorIDs atomic.Int64

func obterEnv(nome, omissao string) string {
	if v := os.Getenv(nome); v != "" {
		return v
	}
	return omissao
}

// novoAmbiente lê o .env, abre o MySQL só de leitura e o produtor Kafka. Não espera pelos serviços.
func novoAmbiente() (*Ambiente, error) {
	raiz, err := filepath.Abs("../..")
	if err != nil {
		return nil, err
	}
	env, err := lerEnv(filepath.Join(raiz, ".env"))
	if err != nil {
		return nil, fmt.Errorf("ler o .env (o script copia o .env.example se não existir): %w", err)
	}
	for _, chave := range []string{"MYSQL_ROOT_PASSWORD", "GESTOR_UTILIZADOR", "GESTOR_PALAVRA_PASSE", "KAFKA_SENHA_ADMIN"} {
		if env[chave] == "" {
			return nil, fmt.Errorf("o .env não tem %s", chave)
		}
	}
	jar, _ := cookiejar.New(nil)
	// transaction_read_only: o MySQL recusa qualquer escrita nesta ligação (os testes só verificam).
	dsn := fmt.Sprintf("root:%s@tcp(%s)/?parseTime=true&loc=UTC&transaction_read_only=1",
		env["MYSQL_ROOT_PASSWORD"], mysqlEndereco)
	bd, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	prod, err := kafka.NovoProdutor(kafka.Config{Brokers: strings.Split(kafkaBrokers, ","),
		Origem: "teste-integracao", Instancia: "teste-integracao",
		Utilizador: kafka.UtilizadorAdmin, Senha: env["KAFKA_SENHA_ADMIN"]})
	if err != nil {
		return nil, err
	}
	return &Ambiente{
		raiz: raiz, env: env, utilizador: env["GESTOR_UTILIZADOR"],
		http:     &http.Client{Jar: jar, Timeout: 15 * time.Second},
		bd:       bd,
		produtor: prod,
		execucao: strconv.FormatInt(time.Now().Unix()%46656, 36), // 3 caracteres, muda a cada segundo
	}, nil
}

func (a *Ambiente) fechar() {
	a.produtor.Fechar()
	a.bd.Close()
}

// lerEnv lê um ficheiro KEY=valor (linhas vazias e # ignoradas, aspas à volta retiradas).
func lerEnv(caminho string) (map[string]string, error) {
	f, err := os.Open(caminho)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		linha := strings.TrimSpace(s.Text())
		if linha == "" || strings.HasPrefix(linha, "#") {
			continue
		}
		k, v, ok := strings.Cut(linha, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out, s.Err()
}

// ---------------------------------------------------------------------------------------------------------------
// Esperas
// ---------------------------------------------------------------------------------------------------------------

// intervaloEspera é o passo do polling.
const intervaloEspera = 500 * time.Millisecond

// esperar repete cond até devolver verdadeiro ou o prazo acabar. Nunca dorme um tempo fixo à espera de um efeito.
func esperar(prazo time.Duration, cond func() bool) bool {
	limite := time.Now().Add(prazo)
	for {
		if cond() {
			return true
		}
		if time.Now().After(limite) {
			return false
		}
		time.Sleep(intervaloEspera)
	}
}

// esperarAte é esperar num teste: se o prazo acabar, o teste falha com a descrição do que faltou.
func esperarAte(t testing.TB, prazo time.Duration, descricao string, cond func() bool) {
	t.Helper()
	inicio := time.Now()
	if !esperar(prazo, cond) {
		t.Fatalf("passaram %s sem: %s", prazo, descricao)
	}
	t.Logf("%s (%.1f s)", descricao, time.Since(inicio).Seconds())
}

// ---------------------------------------------------------------------------------------------------------------
// Eventos físicos (C1)
// ---------------------------------------------------------------------------------------------------------------

// novoID devolve um identificador único nesta execução, com o prefixo do teste (ex. T45DUP-k3x-7).
func (a *Ambiente) novoID(prefixo string) string {
	return fmt.Sprintf("%s-%s-%d", prefixo, a.execucao, contadorIDs.Add(1))
}

// instante formata um instante como o contrato pede (RFC 3339, UTC, milissegundos).
func instante(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// evento é um evento físico em bruto: um mapa, para os testes poderem tirar campos ou pôr valores inválidos.
type evento map[string]any

// eventoSensor monta um evento de um sensor de vaga: OCUPACAO (estado OCUPADO) ou LIBERTACAO (LIVRE).
func eventoSensor(id, fonte, espaco string, tipo mensagens.TipoEvento, em time.Time) evento {
	estado := mensagens.EspacoOcupado
	if tipo == mensagens.EventoLibertacao {
		estado = mensagens.EspacoLivre
	}
	return evento{"evento_id": id, "fonte_id": fonte, "espaco_id": espaco, "viatura_id": nil,
		"tipo_evento": string(tipo), "estado": string(estado), "timestamp": instante(em)}
}

// eventoCancela monta uma ENTRADA ou SAIDA de uma cancela (sem estado: o contrato não o aceita nestes tipos).
func eventoCancela(id, fonte, acesso string, tipo mensagens.TipoEvento, em time.Time) evento {
	return evento{"evento_id": id, "fonte_id": fonte, "espaco_id": acesso, "viatura_id": nil,
		"tipo_evento": string(tipo), "timestamp": instante(em)}
}

// enviar faz POST /eventos ao C1 com uma lista de eventos e exige 202 com todos aceites.
func (a *Ambiente) enviar(t testing.TB, eventos ...evento) {
	t.Helper()
	corpo, err := json.Marshal(eventos)
	if err != nil {
		t.Fatalf("serializar eventos: %v", err)
	}
	resp, err := http.Post(urlC1+"/eventos", "application/json", bytes.NewReader(corpo))
	if err != nil {
		t.Fatalf("POST /eventos: %v", err)
		return // só chega aqui fora de um teste (sonda do TestMain)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /eventos: %d %s", resp.StatusCode, b)
	}
	var r struct {
		Aceites int `json:"aceites"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Aceites != len(eventos) {
		t.Fatalf("POST /eventos: aceites %d de %d (%s)", r.Aceites, len(eventos), b)
	}
}

// ---------------------------------------------------------------------------------------------------------------
// C0 (API do Gestor)
// ---------------------------------------------------------------------------------------------------------------

// entrar abre uma sessão no C0 com o Gestor do .env. O cookie fica no cliente.
func (a *Ambiente) entrar() error {
	corpo, _ := json.Marshal(map[string]string{"utilizador": a.utilizador, "palavra_passe": a.env["GESTOR_PALAVRA_PASSE"]})
	resp, err := a.http.Post(urlC0+"/api/sessao", "application/json", bytes.NewReader(corpo))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("POST /api/sessao: %d %s", resp.StatusCode, b)
	}
	return nil
}

// pedir faz um pedido ao C0 e devolve o estado e o corpo. As escritas levam o cabeçalho anti-CSRF.
func (a *Ambiente) pedir(metodo, caminho string, corpo any) (int, []byte, error) {
	var leitor io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return 0, nil, err
		}
		leitor = bytes.NewReader(b)
	}
	req, err := http.NewRequest(metodo, urlC0+caminho, leitor)
	if err != nil {
		return 0, nil, err
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if metodo != http.MethodGet {
		req.Header.Set("X-Requested-With", "twinpark")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// ler faz GET ao C0 e descodifica a resposta, que tem de ser 200.
func (a *Ambiente) ler(t testing.TB, caminho string, destino any) {
	t.Helper()
	estado, b, err := a.pedir(http.MethodGet, caminho, nil)
	if err != nil {
		t.Fatalf("GET %s: %v", caminho, err)
		return
	}
	if estado != http.StatusOK {
		t.Fatalf("GET %s: %d %s", caminho, estado, b)
		return
	}
	if err := json.Unmarshal(b, destino); err != nil {
		t.Fatalf("GET %s: resposta ilegível: %v (%s)", caminho, err, b)
	}
}

// estadoAPI é o corpo de GET /api/estado.
type estadoAPI struct {
	Espacos []mensagens.EstadoEspacoMsg `json:"espacos"`
	Parques []mensagens.EstadoParqueMsg `json:"parques"`
}

// espaco devolve o estado de um espaço tal como o Gestor o vê (falso se o C0 ainda não o tem).
func (a *Ambiente) espaco(t testing.TB, id string) (mensagens.EstadoEspacoMsg, bool) {
	t.Helper()
	var e estadoAPI
	a.ler(t, "/api/estado", &e)
	for _, s := range e.Espacos {
		if s.EspacoID == id {
			return s, true
		}
	}
	return mensagens.EstadoEspacoMsg{}, false
}

// parque devolve a ocupação de um parque tal como o Gestor a vê.
func (a *Ambiente) parque(t testing.TB, id string) (mensagens.EstadoParqueMsg, bool) {
	t.Helper()
	var e estadoAPI
	a.ler(t, "/api/estado", &e)
	for _, p := range e.Parques {
		if p.ParqueID == id {
			return p, true
		}
	}
	return mensagens.EstadoParqueMsg{}, false
}

// ultimoEvento devolve o último evento aplicado a um espaço ("" se nenhum).
func ultimoEvento(e mensagens.EstadoEspacoMsg) string {
	if e.UltimoEventoID == nil {
		return ""
	}
	return *e.UltimoEventoID
}

// espacoCom diz se o espaço está no estado dado e o último evento aplicado é o indicado.
func (a *Ambiente) espacoCom(t testing.TB, id string, estado mensagens.EstadoEspaco, eventoID string) bool {
	e, ok := a.espaco(t, id)
	return ok && e.Estado == estado && ultimoEvento(e) == eventoID
}

// garantirLivre deixa o espaço LIVRE antes de um teste (num Compose reaproveitado, com MANTER=1, pode ter ficado
// OCUPADO de uma execução anterior). Uma OCUPACAO sobre um espaço já ocupado é um heartbeat: o C2 aplica-a sem mudar
// o último evento, e o teste não a conseguiria distinguir.
func (a *Ambiente) garantirLivre(t testing.TB, espaco string) {
	t.Helper()
	if e, ok := a.espaco(t, espaco); !ok || e.Estado != mensagens.EspacoOcupado {
		return
	}
	id := a.novoID("PREP")
	a.enviar(t, eventoSensor(id, "SENSOR-"+espaco, espaco, mensagens.EventoLibertacao, time.Now().UTC().Add(-500*time.Millisecond)))
	esperarAte(t, 20*time.Second, espaco+" livre antes do teste", func() bool {
		return a.espacoCom(t, espaco, mensagens.EspacoLivre, id)
	})
}

// anomalias lista as anomalias registadas de uma fonte (GET /api/anomalias, como o Gestor as filtra).
func (a *Ambiente) anomalias(t testing.TB, fonte string) []acessobd.AnomaliaRegistada {
	t.Helper()
	var out []acessobd.AnomaliaRegistada
	a.ler(t, "/api/anomalias?limite=500&fonte="+url.QueryEscape(fonte), &out)
	return out
}

// motivoDe tira o código do motivo registado ("DUPLICADO: evento_id já processado" → "DUPLICADO").
func motivoDe(an acessobd.AnomaliaRegistada) mensagens.MotivoAnomalia {
	m, _, _ := strings.Cut(an.Motivo, ":")
	return mensagens.MotivoAnomalia(strings.TrimSpace(m))
}

// anomaliasDoEvento devolve os motivos das anomalias registadas de uma fonte para um evento.
func (a *Ambiente) anomaliasDoEvento(t testing.TB, fonte, eventoID string) []mensagens.MotivoAnomalia {
	t.Helper()
	var out []mensagens.MotivoAnomalia
	for _, an := range a.anomalias(t, fonte) {
		if an.EventoID != nil && *an.EventoID == eventoID {
			out = append(out, motivoDe(an))
		}
	}
	return out
}

// alertas lista os alertas que o Gestor vê.
func (a *Ambiente) alertas(t testing.TB) []mensagens.Alerta {
	t.Helper()
	var out []mensagens.Alerta
	a.ler(t, "/api/alertas", &out)
	return out
}

// atribuicoes lista as atribuições de um serviço que o Gestor vê.
func (a *Ambiente) atribuicoes(t testing.TB, servico string) []mensagens.Atribuicao {
	t.Helper()
	var todas, out []mensagens.Atribuicao
	a.ler(t, "/api/alocacoes", &todas)
	for _, at := range todas {
		if at.ServicoID == servico {
			out = append(out, at)
		}
	}
	return out
}

// atribuicaoEm devolve a atribuição de um serviço num estado (a primeira que encontrar).
func (a *Ambiente) atribuicaoEm(t testing.TB, servico string, estado mensagens.EstadoAtribuicao) (mensagens.Atribuicao, bool) {
	for _, at := range a.atribuicoes(t, servico) {
		if at.Estado == estado {
			return at, true
		}
	}
	return mensagens.Atribuicao{}, false
}

// ---------------------------------------------------------------------------------------------------------------
// Kafka e MySQL
// ---------------------------------------------------------------------------------------------------------------

// publicarEscala publica uma escala no tópico escalas, como o adaptador do C1 faz com o Sistema de Escalas.
func (a *Ambiente) publicarEscala(t testing.TB, e mensagens.Escala) {
	t.Helper()
	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	if _, err := a.produtor.Publicar(ctx, mensagens.TopicoEscalas, e.ServicoID, mensagens.TipoEscala, e); err != nil {
		t.Fatalf("publicar a escala de %s: %v", e.ServicoID, err)
	}
}

// contar corre uma consulta COUNT(*) só de leitura.
func (a *Ambiente) contar(t testing.TB, consulta string, args ...any) int {
	t.Helper()
	var n int
	if err := a.bd.QueryRow(consulta, args...).Scan(&n); err != nil {
		t.Fatalf("consulta %q: %v", consulta, err)
	}
	return n
}

// exportarEstado devolve a projeção do estado do C2 em texto, como scripts/comparar_estado.sh (sem atualizado_em).
func (a *Ambiente) exportarEstado(t testing.TB) string {
	t.Helper()
	var sb strings.Builder
	linhas, err := a.bd.Query(`SELECT espaco_id, estado_atual, IFNULL(ultimo_evento_id,'NULL'),
		IFNULL(DATE_FORMAT(ultimo_evento_em, '%Y-%m-%d %H:%i:%s.%f'),'NULL')
		FROM estado_virtual.estado_espaco ORDER BY espaco_id`)
	if err != nil {
		t.Fatalf("exportar estado_espaco: %v", err)
	}
	for linhas.Next() {
		var c [4]string
		if err := linhas.Scan(&c[0], &c[1], &c[2], &c[3]); err != nil {
			t.Fatalf("exportar estado_espaco: %v", err)
		}
		fmt.Fprintf(&sb, "espaco\t%s\n", strings.Join(c[:], "\t"))
	}
	linhas.Close()
	linhas, err = a.bd.Query(`SELECT parque_id, ocupados, capacidade, IFNULL(ultimo_evento_id,'NULL'),
		IFNULL(DATE_FORMAT(ultimo_evento_em, '%Y-%m-%d %H:%i:%s.%f'),'NULL')
		FROM estado_virtual.ocupacao_parque ORDER BY parque_id`)
	if err != nil {
		t.Fatalf("exportar ocupacao_parque: %v", err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var c [5]string
		if err := linhas.Scan(&c[0], &c[1], &c[2], &c[3], &c[4]); err != nil {
			t.Fatalf("exportar ocupacao_parque: %v", err)
		}
		fmt.Fprintf(&sb, "parque\t%s\n", strings.Join(c[:], "\t"))
	}
	return sb.String()
}

// ---------------------------------------------------------------------------------------------------------------
// Compose
// ---------------------------------------------------------------------------------------------------------------

// compose corre `docker compose` com os ficheiros de teste, na raiz do repositório. env acrescenta variáveis
// (por exemplo RECONSTRUIR=true para o C2).
func (a *Ambiente) compose(t testing.TB, env []string, args ...string) {
	t.Helper()
	completos := []string{"compose"}
	for _, f := range ficheirosCompose {
		completos = append(completos, "-f", f)
	}
	completos = append(completos, args...)
	ctx, cancelar := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancelar()
	cmd := exec.CommandContext(ctx, "docker", completos...)
	cmd.Dir = a.raiz
	cmd.Env = append(os.Environ(), env...)
	inicio := time.Now()
	saida, err := cmd.CombinedOutput()
	if err != nil {
		var sair *exec.ExitError
		if errors.As(err, &sair) || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("docker %s: %v\n%s", strings.Join(completos, " "), err, saida)
		}
		t.Fatalf("docker %s: %v", strings.Join(completos, " "), err)
	}
	t.Logf("docker compose %s (%.1f s)", strings.Join(args, " "), time.Since(inicio).Seconds())
}
