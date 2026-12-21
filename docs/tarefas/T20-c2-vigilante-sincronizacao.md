# T20 — C2: vigilante de sincronização das fontes

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T18, T08 (heartbeat do simulador) | C2 | RNF02, RNF03 |

## Objetivo
Situação "fonte indisponível" da Tabela 4.5: manter o último estado válido e **sinalizar a desatualização**. Os sensores de vaga reenviam o estado periodicamente (*heartbeat*); se uma fonte se cala, o espaço passa a `DESATUALIZADO` e depois `INDISPONIVEL`.

## Ficheiros
- `cmd/c2-estado-virtual/vigilante.go` (+ `vigilante_test.go`)

## Especificação
- Configuração: `LIMIARES_SYNC`, formato `TIPO=desatualizado/indisponivel` separados por vírgula, ex. `SENSOR_VAGA=90s/300s,GPS=120s/600s`. Tipos sem entrada (ex. `CANCELA`, que só envia quando passa uma viatura) **não são vigiados**. `PERIODO_VIGILANCIA` (10s).
- Memória: `ultimoEvento map[fonte_id]time.Time`, atualizado pelo aplicador (T18) em cada evento aplicado (incluindo *heartbeats* sem mudança). No arranque, carregado de `estado.obter_sincronizacao`. Fontes da topologia sem registo começam com o instante de arranque (dá-lhes o prazo completo).
- Função pura:
```go
func Classificar(agora, ultimo time.Time, desat, indisp time.Duration) mensagens.SyncStatus
```
- A cada período, para cada fonte vigiada e ativa: calcula o novo `SyncStatus`; se mudou → `estado.atualizar_sincronizacao` e publica um `EstadoEspacoMsg` do espaço com o **mesmo `estado`** e o novo `sync_status`. Quando um evento volta a chegar, o aplicador repõe `SINCRONIZADO` e publica.
- Na passagem para `INDISPONIVEL`, publica uma anomalia `FONTE_INDISPONIVEL` (uma por episódio).
- O `sync_status` de um espaço é o **pior** das suas fontes (`INDISPONIVEL` > `DESATUALIZADO` > `SINCRONIZADO`).

## Testes
Com `relogio.Falso`: fonte sem eventos durante 95 s → `DESATUALIZADO` (1 publicação); 305 s → `INDISPONIVEL` (+1 publicação, +1 anomalia); evento chega → `SINCRONIZADO`; o `estado` do espaço nunca muda nestas publicações.

## Verificação
```bash
go test ./cmd/c2-estado-virtual/... -run Vigil -v
# integrado com o cenário demo (falha_fonte SENSOR-LUG007 desde 3m), com LIMIARES_SYNC=SENSOR_VAGA=60s/120s:
bash scripts/kafka.sh ler estado | grep LUG007     # DESATUALIZADO por volta dos 4m, INDISPONIVEL por volta dos 5m
```
