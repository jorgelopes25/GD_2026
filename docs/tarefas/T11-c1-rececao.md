# T11 — C1 Aquisição: receção e cadeia de filtros

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T03, T04, T06 | C1 (P1: O1.1.1.i, O1.2.1.i) | RNF01, RNF12 |

## Objetivo
Criar o serviço `c1-aquisicao` com a receção HTTP e UDP e a **estrutura** pipes and filters `receber → validar → deduplicar → ordenar → publicar`. Nesta tarefa, validar, deduplicar e ordenar são filtros de passagem (identidade); T12 e T13 preenchem-nos.

## Ficheiros
```
cmd/c1-aquisicao/main.go        servico.Executar("c1-aquisicao", ...)
cmd/c1-aquisicao/rececao.go     servidores HTTP e UDP
cmd/c1-aquisicao/cadeia.go      tipos dos filtros e ligação por canais
cmd/c1-aquisicao/publicacao.go  filtro final: publica em eventos-validados / anomalias
cmd/c1-aquisicao/*_test.go
```

## Especificação

### Configuração
`PORTA_HTTP` (8081), `PORTA_UDP` (9000), `TAMANHO_MAX_BYTES` (8192), `CAPACIDADE_CANAL` (10000).

### Receção
- `POST /eventos`: corpo com **um** objeto JSON ou uma **lista** de objetos; limite de tamanho `TAMANHO_MAX_BYTES × 100` para listas. Responde `202 {"aceites": n}` logo após pôr no canal (não espera pelo Kafka). Corpo acima do limite → `413`. Canal cheio → `503` com `Retry-After: 1` (*backpressure*, RNF01).
- UDP: cada datagrama é um objeto JSON; datagramas acima do limite são descartados e contados.
- Cada item recebido vira:
```go
type Item struct {
    Bruto      []byte                     // exatamente o que chegou (para anomalias)
    RecebidoEm time.Time                  // relogio.Agora() no momento da receção
    Evento     *mensagens.EventoValidado  // preenchido pelo validador
}
```
- Contadores em `/metricas`: `recebidos_http`, `recebidos_udp`, `rejeitados_tamanho`, `canal_cheio`.

### Cadeia
```go
type Saida struct { Evento *mensagens.EventoValidado; Anomalia *mensagens.Anomalia }
type Filtro interface { Nome() string; Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia) }
```
- Cada filtro corre no seu *goroutine*; canais com capacidade `CAPACIDADE_CANAL`.
- Ordem fixa: `Validador → Deduplicador → Ordenador → Publicador`. Nesta tarefa, `Validador` só faz `json.Unmarshal` para `EventoFisico` (falha → anomalia `JSON_INVALIDO`) e preenche `Evento` com `RecebidoEm`/`ValidadoEm`; `Deduplicador` e `Ordenador` passam tudo.
- O `Publicador` publica com `kafka.Produtor`: eventos em `eventos-validados` com chave `espaco_id`; anomalias em `anomalias` com chave `fonte_id` (ou `espaco_id`, ou `"desconhecida"`), `origem: "c1-aquisicao"`.
- Paragem limpa: ao cancelar o contexto, fecha a receção, deixa os canais esvaziar (máx. 5 s) e fecha o produtor.
- `MarcarPronto()` só depois de o produtor estar ligado (nesta tarefa) — a T12 acrescenta "e o inventário carregado".

### RNF12
O C1 **não tem nenhum cliente de saída** para dispositivos (nem HTTP nem UDP). Escreve um teste `TestSemCanaisDeSaida` que percorre os ficheiros `.go` do pacote (`go/parser`) e falha se encontrar `net.Dial`, `http.Post`, `http.NewRequest` ou `DialUDP`, exceto no ficheiro do adaptador de escalas (`escalas.go`, T14), que só faz `GET` ao sistema de escalas.

## Testes
- HTTP: um objeto → 202 e um item no canal; lista de 3 → 3 itens; JSON inválido → 202 e uma anomalia `JSON_INVALIDO` publicada (no teste, o publicador é substituído por um falso que guarda as mensagens).
- UDP: datagrama válido chega ao canal.
- Canal cheio → 503.
- `TestSemCanaisDeSaida`.

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -race
make up && PORTA_SAUDE=8001 go run ./cmd/c1-aquisicao &
curl -si -X POST localhost:8081/eventos -d '{"evento_id":"EVT001","fonte_id":"SENSOR-CAIS01","espaco_id":"CAIS01","viatura_id":null,"tipo_evento":"OCUPACAO","estado":"OCUPADO","timestamp":"2026-12-17T09:30:00Z"}'
bash scripts/kafka.sh ler eventos-validados     # aparece com chave CAIS01
echo -n '{nao json' | nc -u -w0 localhost 9000
bash scripts/kafka.sh ler anomalias              # JSON_INVALIDO
```
No fim, retira `profiles: [servicos]` da entrada `c1-aquisicao` no `compose.yaml`.
