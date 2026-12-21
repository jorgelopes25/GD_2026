# T06 — Retenção dos tópicos e Compose para os serviços

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T01, T04 | infraestrutura | RNF02, RNF03, RNF06, RNF09 |

## Objetivo
1. Garantir que `eventos-validados` guarda os eventos para sempre (é o registo de eventos do event sourcing; hoje fica com 7 dias).
2. Deixar no `compose.yaml` uma entrada por serviço, pronta a usar à medida que cada um é implementado.

## Ficheiros a alterar
- `scripts/criar_topicos.sh`
- `compose.yaml`
- `.env.example`
- `INFRA.md`

## Passos

### 1. Retenção
Em `criar_topicos.sh`, depois de criar os tópicos, aplica configurações com `kafka-configs.sh --alter` (idempotente, funciona também em tópicos que já existem):

| Tópico | Configuração |
|---|---|
| `eventos-validados` | `retention.ms=-1,retention.bytes=-1` |
| `escalas` | `retention.ms=2592000000` (30 dias) |
| `anomalias` | `retention.ms=2592000000` |
| `estado` | `retention.ms=1209600000` (14 dias) |

Exemplo:
```bash
"$KC" --bootstrap-server "$BS" --alter --entity-type topics --entity-name eventos-validados \
  --add-config retention.ms=-1,retention.bytes=-1
```
No fim, imprime `--describe` das configurações alteradas.

### 2. Serviços no Compose
Substitui o bloco comentado `c9-acesso-dados` por entradas **ativas** para `c0-gateway` … `c9-acesso-dados`, `simulador` e `emulador-gateway`, com uma âncora YAML comum:

```yaml
x-servico-go: &servico-go
  restart: unless-stopped
  environment: &env-comum
    KAFKA_BROKERS: kafka:9092
    NIVEL_LOG: info
    PORTA_SAUDE: "8000"
  depends_on:
    kafka-init: { condition: service_completed_successfully }
  healthcheck:
    test: ["CMD", "wget", "-qO-", "http://localhost:8000/saude"]
    interval: 10s
    timeout: 3s
    retries: 6
    start_period: 15s
```

Cada serviço: `<<: *servico-go`, `build: { context: ., args: { SERVICO: <pasta> } }`, `environment` com `<<: *env-comum` mais as específicas abaixo. **Todos os serviços Go ficam no perfil `servicos`** (`profiles: [servicos]`), e o simulador e o emulador no perfil `teste`, para que `docker compose up -d` continue a arrancar só a infraestrutura enquanto os serviços não existem.

| Serviço | Portas publicadas | Variáveis específicas | Extra |
|---|---|---|---|
| c0-gateway | `8080:8080` | `PORTA_HTTP=8080`, `GESTOR_UTILIZADOR`, `GESTOR_PALAVRA_PASSE`, `SESSAO_INATIVIDADE=15m` | volume `exportacoes:/dados/exportacoes:ro` |
| c1-aquisicao | `8081:8081`, `9000:9000/udp`, `9001:9001/udp` | `PORTA_HTTP=8081`, `PORTA_UDP=9000`, `PORTA_UDP_ZIGSIM=9001`, `URL_ESCALAS=http://simulador:8090/escalas` | |
| c2-estado-virtual | — | `LIMIARES_SYNC=SENSOR_VAGA=90s/300s` | |
| c3-topologia | — | `FICHEIRO_TOPOLOGIA=/dados/topologia_referencia.json` | volume `./dados:/dados:ro` |
| c4-alocacao | — | `PERIODO_ALOCACAO=15s`, `HORIZONTE_ALOCACAO=10m`, `SINALIZACAO_ATIVA=false` | |
| c5-previsao | — | `PERIODO_PREVISAO=30s`, `HORIZONTES=15m,30m,60m`, `LIMIAR_SATURACAO=0.9` | |
| c6-gestao-indicadores | — | `PERIODO_INDICADORES=30s`, `JANELA_INDICADORES=60m`, `SEGREDO_PSEUDONIMIZACAO`, `DIR_EXPORTACOES=/dados/exportacoes` | volume `exportacoes:/dados/exportacoes` |
| c7-simulacao | — | `MYSQL_DSN_SIMULACAO=c7:${C7_DB_PASSWORD}@tcp(mysql-simulacao:3306)/simulacao?parseTime=true&loc=UTC` | depende de `mysql-simulacao` healthy |
| c8-atuacao | — | `URL_EMULADOR=http://emulador-gateway:8095` | |
| c9-acesso-dados | — | `MYSQL_DSN=c9:${C9_DB_PASSWORD}@tcp(mysql-operacional:3306)/?parseTime=true&loc=UTC&multiStatements=false` | depende de `mysql-operacional` healthy; `deploy: { replicas: 2 }`; **sem** `container_name` |
| simulador | `8090:8090` | `URL_C1=http://c1-aquisicao:8081`, `CENARIO=/cenarios/demo.json`, `SEMENTE=42` | perfil `teste`; volumes `./cenarios:/cenarios:ro`, `./dados:/dados:ro` |
| emulador-gateway | `8095:8095` | `PORTA_HTTP=8095`, `FALHA_PCT=5`, `ATRASO_MS=200` | perfil `teste` |

Acrescenta o volume nomeado `exportacoes`. Os serviços que usam o C9 dependem de `c9-acesso-dados` com `condition: service_healthy`.

Como os serviços ainda não existem, a construção falharia: por isso ficam no perfil `servicos`. Escreve no `INFRA.md` que cada tarefa de serviço, ao ficar pronta, retira o perfil `servicos` dessa entrada.

### 3. `.env.example`
Acrescenta `GESTOR_UTILIZADOR=gestor`, `GESTOR_PALAVRA_PASSE=mudar-isto`, `SEGREDO_PSEUDONIMIZACAO=mudar-isto-32-caracteres-no-minimo`.

## Verificação
```bash
docker compose config -q                       # YAML válido
docker compose up -d && docker compose logs kafka-init | tail -20
docker compose exec kafka /opt/kafka/bin/kafka-configs.sh --bootstrap-server localhost:9092 \
  --describe --entity-type topics --entity-name eventos-validados
# esperado: retention.ms=-1
docker compose --profile servicos config --services   # lista os 10 serviços
```

## Não fazer
- Não ponhas palavras-passe reais no `compose.yaml`; só `${VAR}`.
- Não ativas ainda SASL/ACL (T38).
