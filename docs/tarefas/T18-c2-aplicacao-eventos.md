# T18 — C2 Estado Virtual: aplicação dos eventos ao estado

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T13, T17 (operações `estado.*`), T21 ou `cmd/publicar-topologia` (T12) | C2 (P2: O1.1.1.d, O1.2.1.d) | RNF01, RNF02, RNF06 |

## Objetivo
Consumir `eventos-validados`, aplicar uma máquina de estados por espaço e a contagem global do parque, persistir tudo numa só transação (via C9) e publicar as alterações em `estado`. O C2 é o **único escritor** do estado (CQRS).

## Ficheiros
```
cmd/c2-estado-virtual/main.go
cmd/c2-estado-virtual/transicoes.go     lógica pura (+ transicoes_test.go)
cmd/c2-estado-virtual/aplicador.go      ciclo: evento → decisão → C9 → publicação
cmd/c2-estado-virtual/topologia.go      tipos de espaço e capacidade (de `configuracao`)
```

## Especificação

### Lógica pura (`transicoes.go`)
```go
type EstadoAtual struct { Estado mensagens.EstadoEspaco; UltimoEventoID *string; UltimoEventoEm *time.Time }
type Parque struct { ID string; Ocupados, Capacidade int }
type Decisao struct {
    Aplicado      bool
    EstadoNovo    *mensagens.EstadoEspaco   // nil se não muda o estado do espaço
    DeltaParque   int                       // -1, 0 ou +1
    Anomalia      *mensagens.MotivoAnomalia // preenchida quando o evento é rejeitado
    Detalhe       string
}
func Decidir(tipoEspaco mensagens.TipoEspaco, atual EstadoAtual, parque Parque, ev mensagens.EventoValidado) Decisao
```
Regras (por esta ordem):
1. `atual.UltimoEventoEm != nil && ev.Timestamp < *atual.UltimoEventoEm` → não aplicado, anomalia `FORA_DE_SEQUENCIA`.
2. Espaço `CAIS`/`LUGAR`:
   - `OCUPACAO`: se `LIVRE` ou `DESCONHECIDO` → `OCUPADO`; se já `OCUPADO` → aplicado **sem mudança** (é um *heartbeat* ou repetição física; atualiza a sincronização).
   - `LIBERTACAO`: se `OCUPADO` ou `DESCONHECIDO` → `LIVRE`; se já `LIVRE` → aplicado sem mudança.
   - `ENTRADA`/`SAIDA` num cais → `TRANSICAO_INVALIDA` (não deveria passar no C1; defesa em profundidade).
3. Espaço `ACESSO`:
   - `ENTRADA`: se `parque.Ocupados+1 > parque.Capacidade` → `CAPACIDADE_EXCEDIDA`, não aplicado; senão `DeltaParque=+1`.
   - `SAIDA`: se `parque.Ocupados == 0` → `TRANSICAO_INVALIDA` ("saída sem entrada"), não aplicado; senão `DeltaParque=-1`.
   - O estado do espaço `ACESSO` não muda (fica `DESCONHECIDO`).
4. Espaço desconhecido na topologia → `TRANSICAO_INVALIDA`.

### Ciclo (`aplicador.go`)
Arranque:
1. Carrega a topologia (`CarregarAteAoFim(configuracao)`), depois continua a segui-la.
2. `estado.iniciar_parque` com a capacidade do `PARQUE`.
3. `estado.obter_espacos` e `estado.obter_parque` → memória.
4. `estado.obter_posicoes(eventos-validados)` → consumidor `ComPosicoes`.
5. Publica em `estado` o estado atual de **todos** os espaços e do parque (os consumidores são idempotentes; isto cobre o caso "gravou mas não chegou a publicar" antes de uma queda).
6. `MarcarPronto()`.

Por cada evento (sequencial por partição):
1. `Decidir(...)`.
2. `estado.registar_transicao` (chave de ordenação = `espaco_id`) com `aplicado`, `estado_novo`, `ultimo_evento_id_esperado` = o da memória, `parque` se `DeltaParque≠0`.
3. Resposta:
   - OK → atualiza a memória; se `EstadoNovo != nil` publica `EstadoEspacoMsg` (chave `espaco_id`); se `DeltaParque≠0` publica `EstadoParqueMsg` (chave `PARQUE:<id>`).
   - `DUPLICADO` → já estava aplicado: não muda nada, mas republica o estado atual desse espaço; contador `duplicados_bd`.
   - `CONFLITO` → recarrega esse espaço e o parque do C9 e repete `Decidir` uma vez; se voltar a dar conflito, publica anomalia `TRANSICAO_INVALIDA` e avança.
   - Timeout/erro → devolve erro ao consumidor (que repete com *backoff*; a ordem mantém-se).
4. Se a decisão tem `Anomalia` → publica em `anomalias` (`origem: "c2-estado-virtual"`).
5. Métrica `latencia_evento_estado` = `agora − ev.RecebidoEm` no momento da publicação.

A posição Kafka fica guardada em `evento_processado` (a mesma transação), por isso o C2 consome **sem grupo**.

## Testes
- `transicoes_test.go`: tabela com todas as regras acima.
- Teste do aplicador com um `acessobd` falso (interface) e um produtor falso: sequência OCUPACAO, OCUPACAO, LIBERTACAO → publica 2 alterações; ENTRADA com parque cheio → anomalia e nenhuma alteração.

## Verificação
```bash
go test ./cmd/c2-estado-virtual/... -race
# integrado: C9 + C1 + C2 + publicar-topologia
curl -s -X POST localhost:8081/eventos -d '{"evento_id":"E1","fonte_id":"SENSOR-CAIS01","espaco_id":"CAIS01","tipo_evento":"OCUPACAO","timestamp":"'$(date -u +%FT%TZ)'"}'
bash scripts/kafka.sh ler estado | grep CAIS01           # OCUPADO
docker compose exec mysql-operacional sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "SELECT * FROM estado_virtual.estado_espaco"'
```
No fim, retira o perfil `servicos` do `c2-estado-virtual` no `compose.yaml`.
