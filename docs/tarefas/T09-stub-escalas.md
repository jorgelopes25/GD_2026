# T09 — Simulação do Sistema de Escalas Horárias

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T07, T08 (estrutura do simulador) | teste | RNF03, RNF08 |

## Objetivo
O sistema externo de escalas horárias não existe no protótipo. O simulador serve-o num endpoint HTTP, com a mesma escala que usa para gerar os eventos, e consegue simular a sua indisponibilidade.

## Ficheiros
- `cmd/simulador/escalas.go` (+ `escalas_test.go`)
- `docs/contratos.md`: secção "API externa de escalas"

## Especificação
`GET /escalas?desde=<RFC3339>&ate=<RFC3339>` → `200`, JSON:
```json
{
  "gerado_em": "2026-12-17T10:00:00.000Z",
  "servicos": [
    { "servico_id": "S011", "viatura_id": "V-S011", "tipo_viatura": "URBANO", "comprimento_m": 12,
      "espaco_preferido": "CAIS03", "chegada_prevista": "...", "partida_prevista": "..." }
  ]
}
```
- Instantes absolutos: `T0 + offset / velocidade` (com velocidade 1, é `T0 + offset`).
- `partida_prevista` é a **prevista**, sem o `atraso_partida` (o atraso é o que acontece no mundo e o gémeo não sabe).
- Sem parâmetros: devolve os serviços com chegada entre agora−1 h e agora+24 h.
- Ordenado por `chegada_prevista`, depois `servico_id`.
- Também aceita `GET /escalas.csv` com as mesmas colunas (RNF08).

Indisponibilidade:
- Campo opcional no cenário: `"falhas": { "escalas_indisponivel": [ { "desde": "5m", "ate": "7m" } ] }` → nesse intervalo responde `503`.
- `POST /controlo/escalas?disponivel=false|true` muda o estado à mão (para demonstrações).

## Testes
- Filtro `desde`/`ate` correto nos limites (inclusivo no `desde`, exclusivo no `ate`).
- Durante o intervalo de falha devolve 503.
- A partida devolvida não inclui o atraso.

## Verificação
```bash
go test ./cmd/simulador/... -run Escalas -v
go run ./cmd/simulador --transporte ficheiro --saida /dev/null &
curl -s localhost:8090/escalas | jq '.servicos | length'
curl -s -X POST 'localhost:8090/controlo/escalas?disponivel=false' && curl -si localhost:8090/escalas | head -1   # 503
```
