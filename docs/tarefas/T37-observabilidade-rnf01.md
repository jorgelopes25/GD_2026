# T37 — Observabilidade e verificação do RNF01 (desempenho)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T18, T24, T08 | todos | RNF01 |

## Objetivo
Dar um número ao RNF01 ("o estado virtual reflete os eventos sem atrasos que comprometam a operação") e medi-lo.

## Objetivo numérico proposto (registar em `docs/decisoes.md` como PROPOSTA)
Com **50 eventos/s** sustentados durante 5 min: p95 de `recebido_em → estado publicado pelo C2` **< 1 s**, p95 de `GET /api/estado` **< 200 ms**, e zero eventos perdidos.

## Ficheiros
```
cmd/medir-desempenho/main.go
docs/desempenho.md
```
e, se faltarem, as métricas abaixo nos serviços.

## Especificação
### Métricas obrigatórias (`/metricas` de cada serviço, via `internal/metricas`)
| Serviço | Métrica |
|---|---|
| C1 | `recebidos_http`, `recebidos_udp`, `validos`, `rejeitados_<motivo>`, `duplicados`, `latencia_rececao_publicacao` |
| C2 | `aplicados`, `sem_mudanca`, `duplicados_bd`, `conflitos`, `latencia_evento_estado`, `latencia_c9` |
| C9 | `pedidos_<operacao>`, `erros_<codigo>`, `latencia_transacao` |
| C0 | `pedidos_http`, `latencia_http_<rota>`, `clientes_sse` |
| C4/C5/C6 | `duracao_ciclo` |

### `cmd/medir-desempenho`
1. Gera carga: `--taxa 50 --duracao 5m` eventos OCUPACAO/LIBERTACAO válidos e alternados nos 40 lugares, enviados ao C1 por HTTP (IDs únicos, timestamps atuais).
2. Em paralelo, faz `GET /api/estado` a 5 pedidos/s autenticado e mede a latência.
3. No fim, espera 10 s, recolhe `/metricas` do C1, C2 e C9 (portas expostas temporariamente ou via `docker compose exec ... wget -qO-`), conta as linhas em `evento_processado` e compara com o número enviado.
4. Imprime uma tabela e escreve-a em Markdown.

### `docs/desempenho.md`
Ambiente (máquina, Docker, n.º de réplicas do C9), objetivo, resultados (p50/p95/p99/máx), eventos enviados vs aplicados, conclusão (cumpre/não cumpre) e, se não cumprir, onde está o tempo (C1, C9, C2) — isto alimenta a decisão D5.

## Verificação
```bash
make up-teste
go run ./cmd/medir-desempenho --taxa 50 --duracao 5m --saida docs/desempenho.md
```
