# T04 — Biblioteca comum dos serviços

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T03 | transversal | RNF01, RNF03, RNF09 |

## Objetivo
Criar os pacotes que todos os serviços usam para configuração, logging, tempo, Kafka, arranque/paragem e saúde, para que cada serviço tenha só lógica própria.

## Antes de começar
- `internal/mensagens` existe e os testes passam (T03).
- Lê `cmd/verificar-infra/main.go` (reaproveita `carregarEnv` e `valor`).

## Ficheiros a criar
```
internal/config/config.go (+ _test)
internal/registo/registo.go
internal/relogio/relogio.go, falso.go (+ _test)
internal/metricas/metricas.go (+ _test)
internal/kafka/produtor.go, consumidor.go, compactado.go, cliente.go (+ _test)
internal/servico/servico.go (+ _test)
cmd/exemplo-eco/main.go   serviço de demonstração (apagar não; serve de modelo)
```

## Especificação

### `internal/config`
```go
func CarregarEnv(caminho string)                 // igual a carregarEnv do verificar-infra
func Texto(chave, omissao string) string
func Inteiro(chave string, omissao int) int      // valor inválido → log de aviso e omissão
func Real(chave string, omissao float64) float64
func Duracao(chave string, omissao time.Duration) time.Duration
func Booleano(chave string, omissao bool) bool
func Lista(chave string, omissao []string) []string   // separada por vírgulas, sem espaços
type Comum struct { Servico, Instancia, NivelLog string; KafkaBrokers []string; PortaSaude int }
func CarregarComum(servico string) Comum          // chama CarregarEnv(".env"); Instancia = INSTANCIA ou os.Hostname()
```

### `internal/registo`
`func Novo(servico, instancia, nivel string) *slog.Logger` — `slog.NewJSONHandler(os.Stdout)`, atributos fixos `servico` e `instancia`.

### `internal/relogio`
```go
type Relogio interface {
    Agora() time.Time                          // sempre UTC
    NovoTicker(d time.Duration) Ticker
    Apos(d time.Duration) <-chan time.Time
}
type Ticker interface { C() <-chan time.Time; Parar() }
func Real() Relogio
func NovoFalso(inicio time.Time) *Falso         // Avancar(d) dispara tickers e Apos vencidos; seguro para concorrência
```

### `internal/metricas`
```go
type Registo struct{...}
func Novo() *Registo
func (r *Registo) Contador(nome string) *Contador        // Inc(), Somar(n)
func (r *Registo) Latencia(nome string) *Latencia        // Observar(d); guarda as últimas 10 000 amostras
func (r *Registo) Instantaneo() map[string]any           // contadores + p50/p95/p99/máx/n de cada latência, em ms
```

### `internal/kafka`
```go
type Config struct { Brokers []string; Origem, Instancia string; Log *slog.Logger }

type Produtor struct{...}
func NovoProdutor(cfg Config) (*Produtor, error)        // kgo com idempotência (por omissão no franz-go), acks=all
// Publicar embrulha payload num Envelope (mensagens.NovoEnvelope) e produz de forma síncrona.
func (p *Produtor) Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...OpcaoPublicar) (mensagens.Envelope, error)
func ComCorrelacao(id string) OpcaoPublicar
func (p *Produtor) Fechar()

type Mensagem struct { Topico string; Particao int32; Posicao int64; Chave string; Envelope mensagens.Envelope }
type Tratador func(ctx context.Context, m Mensagem) error
var ErrDescartar = errors.New("mensagem descartada")   // o tratador devolve-o para saltar uma mensagem venenosa

type Consumidor struct{...}
func NovoConsumidor(cfg Config, topicos []string, opcoes ...OpcaoConsumidor) (*Consumidor, error)
func ComGrupo(grupo string) OpcaoConsumidor                          // commit manual dos offsets após o tratador
func ComPosicoes(pos map[string]map[int32]int64) OpcaoConsumidor     // sem grupo; começa em pos+1; partições ausentes desde o início
func DesdeOInicio() OpcaoConsumidor                                   // sem grupo
func DesdeOFim() OpcaoConsumidor                                      // sem grupo
func DesdeInstante(t time.Time) OpcaoConsumidor                       // sem grupo; kgo.NewOffset().AfterMilli
// Executar bloqueia até ctx terminar. Para cada registo: Desembrulhar o envelope (JSON inválido → log ERROR e salta),
// chamar o tratador; nil → avança (e marca para commit se houver grupo);
// ErrDescartar → log WARN e avança; outro erro → repete com backoff exponencial (100 ms até 10 s), sem avançar.
func (c *Consumidor) Executar(ctx context.Context, t Tratador) error
func (c *Consumidor) Fechar()

// CarregarAteAoFim lê os tópicos desde o início até às marcas de água atuais (kadm.ListEndOffsets),
// chama f para cada mensagem e devolve as posições finais (para depois usar ComPosicoes).
func CarregarAteAoFim(ctx context.Context, cfg Config, topicos []string, f func(Mensagem) error) (map[string]map[int32]int64, error)
```
O commit com grupo é feito de forma síncrona a cada 500 ms e no `Fechar`, só de registos já tratados (`kgo.DisableAutoCommit` + `CommitRecords`/`CommitUncommittedOffsets` após marcar). Documenta no código que a entrega é **pelo menos uma vez**.

### `internal/servico`
```go
type Base struct { Cfg config.Comum; Log *slog.Logger; Metricas *metricas.Registo; Relogio relogio.Relogio }
func (b *Base) MarcarPronto()      // /saude passa a 200
// Executar: carrega config, cria Base, abre servidor HTTP em PORTA_SAUDE com GET /saude (503 até pronto, depois 200 {"estado":"pronto"})
// e GET /metricas (JSON de Metricas.Instantaneo()), trata SIGINT/SIGTERM cancelando o contexto, espera por arrancar
// devolver e termina com código 1 se devolver erro diferente de context.Canceled.
func Executar(nome string, arrancar func(ctx context.Context, b *Base) error)
```

### `cmd/exemplo-eco`
Serviço de 30–40 linhas que usa `servico.Executar`, consome `comandos-gestor` com grupo `exemplo-eco`, regista cada mensagem e publica em `respostas-gestor` um `RespostaGestor{sucesso:true, codigo:"OK"}` com a mesma correlação. Serve de modelo para os outros serviços. Nota no topo: "Exemplo; não entra no Compose".

## Testes
- `config`: valores por omissão e inválidos.
- `relogio.Falso`: `Avancar` dispara ticker o número certo de vezes.
- `metricas`: percentis de uma sequência conhecida.
- `kafka`: teste com build tag `integracao` (ficheiro `kafka_integracao_test.go`, `//go:build integracao`) que publica 100 mensagens num tópico existente (`indicadores`) com chave fixa, consome com `ComGrupo` e confirma ordem e ausência de perdas; e um teste de `CarregarAteAoFim` em `configuracao`.

## Verificação
```bash
go test ./internal/...
make up && go test -tags=integracao ./internal/kafka/...
PORTA_SAUDE=8000 go run ./cmd/exemplo-eco &   # noutro terminal:
curl -s localhost:8000/saude; curl -s localhost:8000/metricas
```

## Não fazer
- Não uses o auto-commit do franz-go.
- Não cries tópicos a partir do código (`auto.create.topics` está desligado de propósito).
