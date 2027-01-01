# T19 — C2: recuperação e reconstrução do estado

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T18, T06 (retenção infinita) | C2 | RNF03, RNF06 |

## Objetivo
Demonstrar o event sourcing: (a) depois de uma paragem, o C2 retoma exatamente de onde estava; (b) a projeção pode ser apagada e reconstruída a partir de `eventos-validados`, com resultado idêntico.

## Ficheiros
- `cmd/c2-estado-virtual/reconstrucao.go` (+ teste de integração)
- `cmd/c2-estado-virtual/main.go` (flag)
- `scripts/comparar_estado.sh`

## Especificação
- A retoma após paragem já resulta da T18 (posições em `evento_processado`). Escreve um teste que o prova (abaixo).
- Flag `--reconstruir` (ou `RECONSTRUIR=true`):
  1. Recusa se `CONFIRMAR_RECONSTRUCAO != "sim"` (proteção).
  2. `estado.limpar_projecao{confirmacao:"APAGAR"}`.
  3. `estado.iniciar_parque` com `ocupados=0`.
  4. Consome `eventos-validados` `DesdeOInicio`, com o mesmo aplicador, **sem publicar** em `estado` nem em `anomalias` durante a reconstrução (para não duplicar efeitos a jusante).
  5. Ao chegar às marcas de água do início, publica o estado completo uma vez e continua em modo normal.
  6. Regista no log: eventos relidos, duração, estado final (n.º ocupados).
- `scripts/comparar_estado.sh`: exporta `estado_virtual.estado_espaco` (ordenado por `espaco_id`, sem `atualizado_em`) e `ocupacao_parque` para um ficheiro; com 2 ficheiros, faz `diff`.

## Testes de aceitação (manuais ou `//go:build integracao`)
1. Correr o simulador (cenário demo) 3 min. `docker compose stop c2-estado-virtual`. Esperar 1 min (o simulador continua). `docker compose start c2-estado-virtual`. Esperar 30 s. **Esperado**: `bash scripts/kafka.sh atraso` sem atraso; o estado coincide com o "estado esperado" do resumo do simulador para os espaços sem falhas injetadas.
2. `scripts/comparar_estado.sh antes.txt`; reconstruir; `scripts/comparar_estado.sh depois.txt`; `diff antes.txt depois.txt` vazio.

## Verificação
```bash
go test ./cmd/c2-estado-virtual/...
bash scripts/comparar_estado.sh /tmp/antes.txt
docker compose run --rm -e RECONSTRUIR=true -e CONFIRMAR_RECONSTRUCAO=sim c2-estado-virtual   # ou go run com a flag
bash scripts/comparar_estado.sh /tmp/depois.txt && diff /tmp/antes.txt /tmp/depois.txt && echo idêntico
```
Põe no relatório a duração e o número de eventos relidos.
