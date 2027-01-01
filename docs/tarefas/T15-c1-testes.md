# T15 — C1: testes da cadeia completa

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T11, T12, T13 | C1 | RNF02 |

## Objetivo
Provar, sem Kafka, que a cadeia completa trata cada situação da Tabela 4.5 do relatório como esperado, e atingir pelo menos 80% de cobertura nos filtros.

## Ficheiros
- `cmd/c1-aquisicao/cadeia_test.go`
- `cmd/c1-aquisicao/testdata/tabela45/*.json` (um ficheiro por caso)

## Especificação
- Monta a cadeia real (`Validador → Deduplicador → Ordenador`) com `relogio.Falso`, inventário carregado de `dados/topologia_referencia.json` via `internal/dadosref`, e um `Publicador` falso que guarda o que receberia.
- Um teste de tabela com os casos:

| Caso | Entrada | Esperado |
|---|---|---|
| Evento válido | OCUPACAO do SENSOR-CAIS01 | 1 em `eventos-validados`, 0 anomalias |
| Evento duplicado | o mesmo 2× | 1 evento, 1 anomalia `DUPLICADO` |
| Evento inválido (×4) | campo em falta, tipo inválido, JSON truncado, timestamp futuro | 0 eventos, 1 anomalia com o motivo certo |
| Sensor desconhecido | SENSOR-FANTASMA | `SENSOR_DESCONHECIDO` |
| Fora de sequência (dentro da janela) | t=3, t=1, t=2 | 3 eventos por ordem 1, 2, 3 |
| Fora de sequência (fora da janela) | t=3 libertado, depois t=1 | `FORA_DE_SEQUENCIA` |
| Espaço incoerente | SENSOR-CAIS01 com espaco_id CAIS02 | `ESPACO_INCOERENTE` |
| Tipo incompatível | CANCELA-N com OCUPACAO | `TIPO_INCOMPATIVEL` |

(“Fonte indisponível” e “fim de reserva com presença física” são do C2 e do C4.)
- Um teste de propriedade simples: 1000 eventos gerados com o simulador (`--sem-espera`, semente 7, ficheiro) passados pela cadeia → por cada espaço, timestamps não decrescentes e sem `evento_id` repetido na saída.

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -race -coverprofile=/tmp/c1.out
go tool cover -func=/tmp/c1.out | grep -E 'validador|deduplicador|ordenador'   # ≥ 80%
```
