# T16 — C9 Acesso a Dados: protocolo pedido/resposta sobre Kafka

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T03, T04, T05, T06 | C9, transversal | RNF01, RNF04, RNF06 |

## Objetivo
1. Um mecanismo genérico de pedido/resposta sobre Kafka (`internal/pedidoresposta`), usado pelo C9 e, mais tarde, pelos comandos do Gestor (T22).
2. O serviço `c9-acesso-dados` com um registo de **operações com nome** que correm cada uma numa transação MySQL.
3. O cliente `internal/acessobd` que os outros serviços usam.
4. **Medir a latência** de ida e volta para a decisão D5.

## Ficheiros
```
internal/pedidoresposta/cliente.go, servidor.go (+ _test, + integracao_test.go com //go:build integracao)
internal/acessobd/acessobd.go (+ _test)
cmd/c9-acesso-dados/main.go
cmd/c9-acesso-dados/registo.go        tipo Operacao e mapa de operações
cmd/c9-acesso-dados/executor.go       transação, idempotência, erros
cmd/c9-acesso-dados/operacoes_sistema.go   sistema.ping, sistema.limpar_pedidos
cmd/medir-c9/main.go                  ferramenta de medição
```

## Especificação

### `internal/pedidoresposta`
```go
// Cliente: envia para topicoPedidos e espera a resposta em topicoRespostas.
type Cliente struct{...}
func NovoCliente(cfg kafka.Config, topicoPedidos, topicoRespostas, tipoPedido, tipoResposta string) (*Cliente, error)
// Pedir publica (chave = chaveOrdenacao, ou correlacaoID se vazia) e bloqueia até à resposta com o mesmo correlacao_id ou ctx expirar.
func (c *Cliente) Pedir(ctx context.Context, chaveOrdenacao string, payload any) (mensagens.Envelope, error)
func (c *Cliente) Fechar()
```
- **Encaminhamento das respostas**: o cliente consome `topicoRespostas` **sem grupo** (`DesdeOFim`) e mantém `map[correlacaoID]chan Envelope`. Ignora respostas cuja chave não seja `ChaveResposta(origem, instancia)` própria. Assim cada réplica de um serviço recebe só as suas respostas.
- **Corrida no arranque**: `NovoCliente` só devolve depois de o consumidor estar atribuído às partições e posicionado no fim (usa `kadm` para ler os offsets finais e `ComPosicoes`).
- O `correlacao_id` é `mensagens.NovoID`. Pedidos com o contexto expirado são retirados do mapa.

```go
// Servidor: consome topicoPedidos num grupo e responde em topicoRespostas com chave = ChaveResposta(env.Origem, env.Instancia).
type Tratador func(ctx context.Context, pedido mensagens.Envelope) (payloadResposta any)
func Servir(ctx context.Context, cfg kafka.Config, grupo, topicoPedidos, topicoRespostas, tipoResposta string, t Tratador) error
```
O servidor processa as mensagens de cada partição **em sequência** (garante a ordem por chave). Uma partição não bloqueia a outra.

### C9 — operações
```go
type Operacao struct {
    Nome      string
    Esquemas  []string                                                             // só para documentação/auditoria
    Executar  func(ctx context.Context, tx *sql.Tx, params json.RawMessage) (any, error)
    SoLeitura bool                                                                  // usa transação READ ONLY
}
var operacoes = map[string]Operacao{}
func registar(op Operacao)   // chamado em init() de cada operacoes_<dominio>.go; nome duplicado → panic no arranque
```
Executor, para cada `PedidoBD`:
1. Operação desconhecida → `RespostaBD{sucesso:false, codigo:"INVALIDO", erro:"operação desconhecida: X"}`.
2. Se `controlo.pedido_processado` já tem o `pedido_id` → devolve a resposta guardada (idempotência em reenvios).
3. `BEGIN` (com `TIMEOUT_TRANSACAO`, 5 s) → `Executar` → se erro, `ROLLBACK`; senão grava em `controlo.pedido_processado` (só se não for `SoLeitura`) **na mesma transação** → `COMMIT`.
4. Erros tipificados em `cmd/c9-acesso-dados/executor.go` e mapeados para o código:
   `ErrNaoEncontrado`→`NAO_ENCONTRADO`, `ErrConflito`→`CONFLITO`, `ErrDuplicado`→`DUPLICADO`, `ErrValidacao`→`INVALIDO`; erro MySQL 1062 (chave duplicada) → `DUPLICADO`; 3819 (CHECK) → `CONFLITO`; outro → `ERRO_INTERNO` (sem expor SQL na mensagem; o detalhe vai para o log).
5. `sistema.limpar_pedidos`: apaga `pedido_processado` com mais de 24 h; corre também num ticker interno de hora a hora.

**Proibido**: construir SQL a partir de `params` (nomes de tabelas, colunas, ordenações). Só `?`.

Configuração: `MYSQL_DSN` (omissão no Mac `c9:<C9_DB_PASSWORD>@tcp(localhost:3306)/?parseTime=true&loc=UTC`), `TIMEOUT_TRANSACAO`, `MAX_LIGACOES` (10). Grupo Kafka: `c9-acesso-dados`. Pronto quando o MySQL responde a `PING` e o servidor está a consumir.

### `internal/acessobd`
```go
type Cliente struct{ ... }
func Novo(cfg kafka.Config) (*Cliente, error)
// Executar envia a operação e descodifica dados para resultado (pode ser nil). Timeout por omissão 5 s.
func (c *Cliente) Executar(ctx context.Context, operacao, chaveOrdenacao string, params, resultado any) error
var ErrTimeout, ErrNaoEncontrado, ErrConflito, ErrDuplicado, ErrInvalido, ErrInterno error  // comparáveis com errors.Is
```

### Medição (`cmd/medir-c9`)
Faz N pedidos `sistema.ping` (que corre `SELECT 1` numa transação) com concorrência C e imprime p50, p95, p99 e máximo. Corre com o C9 em 2 réplicas (`docker compose up -d --scale c9-acesso-dados=2` ou retirando o perfil). Escreve o resultado em `docs/decisoes.md`, na entrada D5, como "Medição".

## Testes
- Unitários do executor com uma `Operacao` falsa e `sqlmock`? **Não** (dependência nova). Em vez disso, testes `//go:build integracao` contra o MySQL do Compose: operação que insere e falha a meio → nada fica gravado; mesmo `pedido_id` 2× → a segunda devolve a resposta guardada e não reexecuta.
- `pedidoresposta` (integração): 1000 pedidos concorrentes de 2 clientes com instâncias diferentes → cada um recebe exatamente as suas respostas, nenhuma perdida.

## Verificação
```bash
go test ./internal/pedidoresposta/... ./internal/acessobd/... ./cmd/c9-acesso-dados/...
make up && go test -tags=integracao ./internal/pedidoresposta/... ./cmd/c9-acesso-dados/...
go run ./cmd/c9-acesso-dados &  go run ./cmd/c9-acesso-dados &   # 2 réplicas no Mac (PORTA_SAUDE=0)
go run ./cmd/medir-c9 -n 2000 -c 20
```
No fim, retira `profiles: [servicos]` do `c9-acesso-dados` no `compose.yaml`.

## Não fazer
- Não exponhas uma operação genérica do tipo "executar SQL".
- Não dês ao C9 credenciais de root.
