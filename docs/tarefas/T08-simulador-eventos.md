# T08 — Simulador de eventos (`cmd/simulador`)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T03, T04, T07 | teste | RNF02 (ensaio), RNF11 |

## Objetivo
Um programa que faz de "mundo físico": lê a topologia e um cenário, mantém um modelo próprio do terminal e envia ao C1 os eventos que os sensores e as cancelas produziriam, com falhas injetadas. **A mesma semente gera exatamente a mesma sequência de eventos.**

## Antes de começar
- `internal/dadosref` (T07) e `internal/mensagens` (T03) existem.
- O simulador **não depende do C1 estar implementado**: tem o modo `--saida ficheiro` para testar sozinho.

## Ficheiros a criar
```
cmd/simulador/main.go          flags, ligação das peças
cmd/simulador/mundo.go         modelo físico do terminal (quem está em que espaço)
cmd/simulador/gerador.go       agenda de eventos a partir do cenário (determinista)
cmd/simulador/falhas.go        injeção de falhas
cmd/simulador/envio.go         envio HTTP/UDP/ficheiro, ao ritmo do relógio
cmd/simulador/escalas.go       servidor GET /escalas (T09 completa)
cmd/simulador/*_test.go
```

## Especificação

### Flags (com variáveis de ambiente equivalentes)
| Flag | Env | Omissão | Significado |
|---|---|---|---|
| `--topologia` | `FICHEIRO_TOPOLOGIA` | `dados/topologia_referencia.json` | |
| `--cenario` | `CENARIO` | `cenarios/demo.json` | |
| `--escala` | `FICHEIRO_ESCALA` | vazio | CSV de um dia em vez dos serviços do cenário |
| `--semente` | `SEMENTE` | `42` | |
| `--velocidade` | `VELOCIDADE` | `1` | 60 = 1 h simulada por minuto real |
| `--destino` | `URL_C1` | `http://localhost:8081` | |
| `--transporte` | `TRANSPORTE` | `http` | `http` \| `udp` \| `ficheiro` |
| `--saida` | `FICHEIRO_SAIDA` | `eventos.jsonl` | para `ficheiro` |
| `--porta-escalas` | `PORTA_ESCALAS` | `8090` | |
| `--sem-espera` | — | false | gera tudo sem esperar pelo relógio (testes) |

### Geração (determinista)
1. Um único `*rand.Rand` (`math/rand/v2`, `rand.New(rand.NewPCG(semente, 0))`). Nunca uses o gerador global nem iteres mapas sem ordenar as chaves.
2. O início do cenário `T0` é o instante de arranque (UTC, truncado ao segundo). Todos os instantes são `T0 + offset`.
3. Para cada serviço do cenário (ou linha da escala), gera:
   - `ENTRADA` em `CANCELA-N` / `ACESSO-N` em `chegada - 30s`;
   - `OCUPACAO` no espaço: o `espaco_preferido` se estiver livre no modelo do mundo nesse instante, senão o primeiro espaço compatível livre por ordem de ID (compatível = tipo de viatura aceite, comprimento ≤ máximo, ATIVO);
   - `LIBERTACAO` em `partida + atraso_partida`;
   - `SAIDA` em `CANCELA-S` / `ACESSO-S` `30s` depois da libertação.
   Se não houver espaço livre, o serviço fica à espera e tenta de 30 em 30 s (regista no log).
4. Lugares aleatórios: chegadas de Poisson com `chegadas_por_hora`, permanência uniforme em `[min, max]`, lugar livre escolhido aleatoriamente.
5. `ocupacao_inicial`: eventos `OCUPACAO` em `T0`.
6. **Heartbeat**: cada sensor de vaga reenvia o seu estado atual (`OCUPACAO` com `estado: OCUPADO` ou `LIBERTACAO` com `estado: LIVRE`) a cada `heartbeat` (com desfasamento aleatório inicial). É assim que o C2 sabe que a fonte está viva (T20).
7. `evento_id`: `"<fonte_id>-<n>"` com `n` sequencial por fonte (determinista). `viatura_id`: `"V-<servico_id>"` nos eventos de cais e cancela, `null` nos lugares aleatórios. `timestamp` = instante do evento.

### Falhas (`falhas.go`), aplicadas depois da geração, com o mesmo RNG
| Falha | Efeito |
|---|---|
| `duplicados_pct` | reenvia o mesmo evento (mesmo `evento_id`) 100–800 ms depois |
| `fora_de_ordem_pct` | troca a ordem de envio de dois eventos consecutivos do mesmo espaço; metade dos casos com atraso > 3 s (para cair fora da janela do C1) |
| `invalidos_pct` | substitui o evento por um corrompido: campo em falta, `tipo_evento` inválido, timestamp 1 h no futuro, ou JSON truncado (rodar pelos 4 tipos) |
| `sensor_desconhecido` | envia `OCUPACAO` da fonte indicada no instante indicado |
| `falha_fonte` | a fonte deixa de enviar qualquer evento a partir de `desde` |

### Envio
- `http`: `POST {destino}/eventos` com um evento por pedido (`Content-Type: application/json`); 3 tentativas com 200 ms de intervalo; erro final → log e continua.
- `udp`: um datagrama JSON por evento para `host:9000` (deriva o host de `--destino`).
- `ficheiro`: uma linha JSON por evento, com o instante de envio previsto.
- O ritmo segue `relogio.Real()` dividido pela velocidade, exceto com `--sem-espera`.
- Expõe `GET /estado` (na porta das escalas) com contadores: enviados, por tipo de falha, erros.

### Fim
Ao terminar a `duracao`, imprime um resumo: eventos por tipo, falhas injetadas por tipo, e **o estado final esperado de cada espaço** (para comparar com o C2 nos testes de integração). Grava esse resumo em `--saida-resumo` (omissão `resumo_simulacao.json`).

## Testes
- Determinismo: duas gerações com a semente 42 e `--sem-espera` → ficheiros idênticos byte a byte; semente 43 → diferente.
- O cenário `demo` produz: `OCUPACAO` de `S010` no `CAIS03` ao minuto 1; `LIBERTACAO` só ao minuto 14; nenhum evento de `SENSOR-LUG007` depois do minuto 3; pelo menos um evento de `SENSOR-FANTASMA`.
- Modelo do mundo: nunca dois serviços no mesmo espaço ao mesmo tempo.

## Verificação
```bash
go test ./cmd/simulador/...
go run ./cmd/simulador --transporte ficheiro --sem-espera --saida /tmp/a.jsonl --semente 42
go run ./cmd/simulador --transporte ficheiro --sem-espera --saida /tmp/b.jsonl --semente 42
cmp /tmp/a.jsonl /tmp/b.jsonl && echo determinista
```
(Usa o diretório temporário da tua sessão em vez de `/tmp`, se tiveres um.)

## Não fazer
- O simulador não lê nenhum tópico Kafka nem a base de dados (é o mundo físico, não sabe o que o gémeo pensa). Ler `alocacoes` fica para depois do MVP.
