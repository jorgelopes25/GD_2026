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

### Notas da implementação (2026-12-29)
- **Reconstrução da janela:** em vez de um consumidor que arranca em `DesdeInstante` e calcula logo, o C6 lê `configuracao` até ao fim e os outros quatro tópicos desde `agora − 2×JANELA_INDICADORES` até às marcas de água (`kafka.CarregarDesdeInstante`, nova em `internal/kafka`), e só depois arranca o cálculo e segue os tópicos (`ComPosicoes`). Assim o primeiro ciclo depois de um reinício não grava valores feitos com metade dos dados.
- **`periodo_fim`** é o instante do ciclo arredondado ao período: repetir o ciclo no mesmo período (por exemplo, depois de um reinício) atualiza as mesmas linhas em `uq_indicador`.
- **`valor_anterior` e `variacao_pct`** vão na mensagem mas não se gravam, porque a tabela não tem colunas para eles. São o valor da linha com `periodo_fim` uma janela antes.
- **Ocupação:** só as transições de `estado` contam (o C2 republica sem mudança), no instante `alterado_em`. DESCONHECIDO fecha o intervalo mas não é uma saída. Uma ocupação cujo início não se viu (o primeiro estado do espaço já era OCUPADO) conta para a taxa e não para a permanência.
- **Denominador da taxa:** todos os CAIS e LUGAR da topologia (os ACESSO ficam de fora), qualquer que seja o estado operacional.
- **Realocação confirmada:** `DECISAO` cuja atribuição fica ATIVA com `substitui_id` preenchido. Rejeições, cancelamentos e a original REALOCADA não contam. As contagens são por identificador (`evento_id`, `atribuicao_id`, `anomalia_id`), por isso as reentregas e as republicações do C4 não contam duas vezes.
- **Sem valor:** sem saídas na janela, `tempo_medio_permanencia` não se publica. Numa contagem, a janela anterior sem dados vale 0 (por exemplo, uma fonte que aparece agora), com `variacao_pct` nula.
- **Limitação:** o C2 só publica `estado` quando o estado muda. Um espaço ocupado desde antes de `agora − 2×janela`, sem mensagens desde então, conta como livre até à próxima mudança.
- **Falha a gravar:** fica no log e numa métrica, e os indicadores publicam-se na mesma (o painel e as regras da T32 usam o tópico).

## Testes
Janela de 60 min com um cais ocupado 30 min → 50%; permanências 10 e 20 min → 15; variação 40%→50% = +25%. Usa `relogio.Falso`. Indicadores que coincidem com contas à mão para um ficheiro de eventos pequeno em `testdata`.

## Verificação
```bash
go test ./cmd/c6-gestao-indicadores/... -run Indic -v
bash scripts/kafka.sh ler indicadores | head
```
