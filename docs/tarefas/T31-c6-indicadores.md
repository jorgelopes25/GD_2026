# T31 — C6 Gestão de Indicadores: indicadores de utilização

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T18, T27, T33 (estrutura do serviço) | C6 (P6.1: O3.1.2.c, O3.1.2.d) | RNF01 |

## Objetivo
Calcular periodicamente indicadores de utilização numa janela deslizante, compará-los com o período anterior, persisti-los e publicá-los.

## Ficheiros
```
cmd/c6-gestao-indicadores/indicadores.go (+ _test)   cálculo puro
cmd/c6-gestao-indicadores/janela.go (+ _test)        histórico em memória
cmd/c9-acesso-dados/operacoes_indicadores.go         (acrescentar)
```

## Especificação

### Fontes
Consumidor **sem grupo** `DesdeInstante(agora - 2×JANELA_INDICADORES)` em `estado`, `eventos-validados`, `alocacoes`, `anomalias`, mais `configuracao` (carregar até ao fim). Assim, depois de um reinício, a janela reconstrói-se sozinha.

### Janela (memória)
- Intervalos de ocupação por espaço: lista de `[inicio, fim)` de OCUPADO (fim aberto se continua).
- Contagens com instante: ENTRADA, SAIDA, ATRIBUICAO, DECISAO (realocações confirmadas), anomalias por `fonte_id`.
- Descarta dados anteriores a `agora − 2×janela`.

### Indicadores (`PERIODO_INDICADORES` 60s, janela `JANELA_INDICADORES` 60m)
| `nome` | `ambito` | Fórmula | `unidade` |
|---|---|---|---|
| `taxa_ocupacao` | `TERMINAL`, `TIPO:CAIS`, `TIPO:LUGAR`, `ZONA:<z>`, `ESPACO:<id>` (só cais) | tempo ocupado / (n.º espaços × duração da janela) | `%` |
| `tempo_medio_permanencia` | `TIPO:CAIS`, `TIPO:LUGAR` | média das durações OCUPADO→LIVRE terminadas na janela | `min` |
| `entradas` / `saidas` | `TERMINAL` | contagem na janela | `viaturas` |
| `atribuicoes` | `TERMINAL` | contagem de ATRIBUICAO | `n` |
| `realocacoes` | `TERMINAL` | DECISAO com proposta confirmada | `n` |
| `anomalias` | `TERMINAL` e `FONTE:<id>` (só as 10 maiores) | contagem | `n` |

Comparação: o mesmo indicador na janela imediatamente anterior → `valor_anterior` e `variacao_pct` (nil se anterior = 0).

Cada ciclo: `indicadores.gravar_indicadores` (lote, `INSERT ... ON DUPLICATE KEY UPDATE` em `uq_indicador`) e publica cada `Indicador` em `indicadores` (chave `ChaveIndicador`). Cálculo sobre uma cópia, fora do *goroutine* de consumo.

## Testes
Janela de 60 min com um cais ocupado 30 min → 50%; permanências 10 e 20 min → 15; variação 40%→50% = +25%. Usa `relogio.Falso`. Indicadores que coincidem com contas à mão para um ficheiro de eventos pequeno em `testdata`.

## Verificação
```bash
go test ./cmd/c6-gestao-indicadores/... -run Indic -v
bash scripts/kafka.sh ler indicadores | head
```
