# T22 — C0 Gateway: servidor HTTP, API REST e comandos do Gestor

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T03, T04, T16 (`internal/pedidoresposta`) | C0 + `internal/gestor` | RNF04, RNF08 |

## Objetivo
1. `internal/gestor`: comandos do Gestor sobre Kafka (cliente no C0, servidor nos serviços).
2. O esqueleto do `c0-gateway`: servidor HTTP, rotas da API, documentação OpenAPI, SSE e ficheiros web embebidos.
A autenticação é a T23; as projeções de leitura são a T24; a interface é a T25. Nesta tarefa as rotas de leitura devolvem o que estiver no `Projecoes` (interface) e as de escrita enviam comandos.

## Ficheiros
```
internal/gestor/cliente.go, servidor.go (+ _test)
cmd/c0-gateway/main.go
cmd/c0-gateway/rotas.go           tabela de rotas
cmd/c0-gateway/api_escrita.go     handlers que enviam comandos
cmd/c0-gateway/api_leitura.go     handlers que leem projeções
cmd/c0-gateway/sse.go             GET /api/stream
cmd/c0-gateway/respostas.go       JSON e erros uniformes
api/openapi.yaml
web/embed.go                      package web; //go:embed index.html css js ; var Ficheiros embed.FS
web/index.html                    página mínima "TwinPark" (a T25 substitui)
```

## Especificação

### `internal/gestor`
```go
// Lado C0
type Cliente struct{...}   // usa pedidoresposta.Cliente com comandos-gestor / respostas-gestor
func NovoCliente(cfg kafka.Config) (*Cliente, error)
func (c *Cliente) Enviar(ctx context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error)
// Lado dos serviços
type TratadorComando func(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor
func Servir(ctx context.Context, cfg kafka.Config, grupo, prefixo string, tratadores map[string]TratadorComando) error
```
`Servir` ignora comandos que não começam por `prefixo` (sem responder); comando com o prefixo mas sem tratador → `RespostaGestor{codigo:"INVALIDO"}`; *panic* no tratador → `ERRO_INTERNO` e log. Funções auxiliares `Ok(dados any)`, `Erro(codigo, mensagem string)`.

### Servidor HTTP
- `PORTA_HTTP` (8080), `TIMEOUT_COMANDO` (5s), `net/http.ServeMux` com padrões de método (Go ≥ 1.22).
- Erros sempre `{"erro": {"codigo": "...", "mensagem": "..."}}`. Mapeamento: `OK`→200/201, `INVALIDO`→400, `PROIBIDO`→403, `NAO_ENCONTRADO`→404, `CONFLITO`→409, timeout→504, outro→500.
- Cabeçalhos de segurança em todas as respostas: `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Content-Security-Policy: default-src 'self'`, `Referrer-Policy: no-referrer`.
- Limite de corpo 1 MiB.

### Rotas
| Método e caminho | Comando / origem | Autenticação (T23) |
|---|---|---|
| `GET /` e estáticos | `web.Ficheiros` | não |
| `GET /saude` | — | não |
| `POST /api/sessao`, `DELETE /api/sessao`, `GET /api/eu` | T23 | — |
| `GET /api/estado` | projeções ESPACO + PARQUE | sim |
| `GET /api/topologia` | projeção CONFIGURACAO | sim |
| `POST /api/topologia/{tipo}` | `topologia.gravar_<tipo>` | GESTOR |
| `PUT /api/topologia/{tipo}/{id}` | `topologia.gravar_<tipo>` | GESTOR |
| `DELETE /api/topologia/{tipo}/{id}?versao=` | `topologia.remover` | GESTOR |
| `GET /api/alocacoes?estado=` | projeção ATRIBUICAO | sim |
| `POST /api/alocacoes/{id}/confirmar` | `alocacao.confirmar_realocacao` | GESTOR |
| `POST /api/alocacoes/{id}/rejeitar` | `alocacao.rejeitar_realocacao` | GESTOR |
| `GET /api/alertas?estado=` | projeção ALERTA | sim |
| `POST /api/alertas/{id}/reconhecer` | `alertas.reconhecer` | GESTOR |
| `GET /api/regras`, `POST /api/regras`, `PUT /api/regras/{id}` | `regras.listar`, `regras.gravar` | GESTOR nas escritas |
| `GET /api/previsoes` | projeção PREVISAO | sim |
| `GET /api/indicadores` | projeção INDICADOR | sim |
| `GET /api/anomalias?fonte=&desde=&ate=&limite=` | `indicadores.listar_anomalias` | sim |
| `POST /api/exportacoes`, `GET /api/exportacoes/{id}/ficheiro` | `exportacao.criar` (T34) | GESTOR |
| `GET /api/simulacoes`, `POST /api/simulacoes`, `POST /api/simulacoes/{id}/executar` | `simulacao.*` (T35) | GESTOR |
| `GET /api/condutor/{servico_id}` | projeção ATRIBUICAO filtrada | não (só leitura, só esse serviço) |
| `GET /api/stream` | SSE | sim |

Nas rotas cujo serviço ainda não existe, o pedido termina em timeout (504): é o comportamento esperado até lá.

### SSE (`/api/stream`)
`Content-Type: text/event-stream`; cada alteração de projeção é enviada como `event: <tipo>\ndata: <json>\n\n`; comentário `: ping` a cada 15 s; o cliente que não lê depressa (canal com 256 lugares cheio) é desligado.
```go
type Difusor struct{...}  // Subscrever() (<-chan Evento, cancelar func()); Publicar(tipo string, dados any)
```

### OpenAPI
`api/openapi.yaml` (OpenAPI 3.1) com todas as rotas acima, esquemas dos corpos (reutiliza os nomes de `docs/contratos.md`) e o esquema de erro. Valida com `npx @redocly/cli lint api/openapi.yaml` se tiveres Node; se não, diz no relatório que não foi validado.

## Testes
`httptest`: cada rota de escrita envia o comando certo (cliente de comandos falso) e mapeia os códigos para HTTP; SSE recebe um evento publicado; ficheiros estáticos servidos.

## Verificação
```bash
go test ./internal/gestor/... ./cmd/c0-gateway/...
go run ./cmd/c0-gateway &
curl -si localhost:8080/ | head -1      # 200
curl -si localhost:8080/saude | head -1
```
