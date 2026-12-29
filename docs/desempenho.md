# Desempenho do estado virtual (RNF01)

> Gerado por `cmd/medir-desempenho` (T37). Volta a gerar-se com o comando da secção 6; a análise da secção 5 é calculada a partir dos números.

## 1. Ambiente

| Item | Valor |
|---|---|
| Data | 2026-12-29 16:40 UTC |
| Anfitrião | darwin/arm64, 10 CPU |
| Docker | 29.10.1, VM com 10 CPU e 7.7 GiB |
| Réplicas do C9 | 2 |
| Janela de ordenação do C1 | 2s |
| Carga | 50 eventos/s durante 5m0s (OCUPACAO/LIBERTACAO alternados nos 40 lugares, por HTTP ao C1); `GET /api/estado` a 5 pedidos/s |

## 2. Objetivos e resultado

| Objetivo | Limite | Medido | Resultado |
|---|---|---|---|
| p95 de `recebido_em → estado publicado` (objetivo da T37) | < 1 s | 2528.5 ms | **não cumpre** — impossível por construção: o C1 retém cada evento 2s (JANELA_ORDENACAO) para o reordenar |
| p95 de `recebido_em → estado publicado` (proposta: janela + 1 s) | < 3s | 2528.5 ms | cumpre |
| p95 de `publicado em eventos-validados → estado publicado` (o que o gémeo acrescenta) | < 1 s | 96.0 ms | cumpre |
| p95 de `GET /api/estado` | < 200 ms | 2.5 ms | cumpre |
| eventos perdidos (aceites pelo C1 e sem registo no C2) | 0 | 0 | cumpre |

## 3. Latências medidas pelo cliente

Instantes tirados dos envelopes Kafka (`criado_em`) e do `recebido_em` do C1, todos do relógio dos contentores. A latência do `GET` é medida no anfitrião.

| Medida | n | p50 | p95 | p99 | máx. |
|---|---|---|---|---|---|
| `recebido_em → estado publicado` (total) | 15000 | 2319.1 ms | 2528.5 ms | 2572.3 ms | 2636.6 ms |
| C1: `recebido_em → eventos-validados` | 15000 | 2264.2 ms | 2486.3 ms | 2505.5 ms | 2520.9 ms |
| C2: `eventos-validados → estado publicado` | 15000 | 60.0 ms | 96.0 ms | 113.0 ms | 149.0 ms |
| `GET /api/estado` | 1500 | 0.9 ms | 2.5 ms | 10.5 ms | 33.2 ms |

## 4. Eventos

| Contagem | Valor |
|---|---|
| Enviados ao C1 | 15000 (50.0/s aceites) |
| Aceites (202) | 15000 |
| Recusados ou com erro de rede | 0 |
| Publicados em `eventos-validados` | 15000 |
| Com estado publicado pelo C2 | 15000 |
| Registados em `evento_processado` | 15000 |
| Perdidos | 0 |
| Erros em `GET /api/estado` | 0 |

## 5. Onde está o tempo

- **C1** (p50 2264.2 ms): a janela de ordenação (2s, libertada a cada 500ms) explica quase tudo; a validação e a publicação são o resto.
- **C2** (p50 60.0 ms, p95 96.0 ms): consumir `eventos-validados`, gravar a transição no C9 por `pedidos-bd`/`respostas-bd` e publicar o estado.
  - Ida e volta ao C9 (`latencia_c9` do C2): p50 3.2 ms. O resto do p50 do C2 (cerca de 56.8 ms) é o trânsito no Kafka entre o C1 e o C2 e a publicação do estado.

Métricas dos serviços no fim da medição (`/metricas`; cada latência guarda as últimas 10 000 amostras, que incluem o arranque):

| Serviço | Métrica | Valor |
|---|---|---|
| c0-gateway-1 | `latencia_http_get_api_estado` | n=1652 · p50 0.2 · p95 0.8 · p99 8.9 · máx. 27.6 ms |
| c1-aquisicao-1 | `latencia_rececao_publicacao` | n=16500 · p50 2264.5 · p95 2486.2 · p99 2505.3 · máx. 2520.9 ms |
| c2-estado-virtual-1 | `latencia_evento_estado` | n=16500 · p50 2320.1 · p95 2528.7 · p99 2570.9 · máx. 2635.9 ms |
| c2-estado-virtual-1 | `latencia_c9` | n=16500 · p50 3.2 · p95 8.9 · p99 13.4 · máx. 30.6 ms |
| c9-acesso-dados-1 | `latencia_transacao` | n=10327 · p50 1.9 · p95 6.4 · p99 12.6 · máx. 31.3 ms |
| c9-acesso-dados-1 | `pedidos_estado.registar_transicao` | 9901 |
| c9-acesso-dados-2 | `latencia_transacao` | n=6797 · p50 2.0 · p95 6.0 · p99 9.3 · máx. 17.3 ms |
| c9-acesso-dados-2 | `pedidos_estado.registar_transicao` | 6599 |

## 6. Como repetir

```bash
docker compose up -d --build     # sem o simulador: a carga é só a do medidor
go run ./cmd/medir-desempenho --taxa 50 --duracao 5m0s --saida docs/desempenho.md
```
