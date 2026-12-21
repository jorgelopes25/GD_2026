# T32 — C6: regras de alerta e alertas emitidos

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T31, T30, T27, T20, T22 (`internal/gestor`) | C6 (P6.2: O3.2.1.c, O3.2.1.d, O3.2.3.d; avaliação acrescentada no passo 5) | RNF07 |

## Objetivo
Transformar indicadores e acontecimentos em alertas para o Gestor, segundo regras versionadas e editáveis, sem repetir o mesmo alerta enquanto a condição se mantém.

## Ficheiros
```
sql/operacional/15_regras_iniciais.sql
cmd/c6-gestao-indicadores/regras.go (+ _test)       avaliação pura
cmd/c6-gestao-indicadores/alertas.go (+ _test)      ciclo de vida
cmd/c6-gestao-indicadores/comandos.go               regras.* e alertas.*
cmd/c9-acesso-dados/operacoes_indicadores.go        (acrescentar)
```

## Especificação

### Regras iniciais (`15_regras_iniciais.sql`, `criada_por='SISTEMA'`, `versao=1`)
| `regra_id` | tipo | métrica | âmbito | condição | duração | severidade |
|---|---|---|---|---|---|---|
| `OCUPACAO_ALTA` | LIMIAR | `taxa_ocupacao` | `TIPO:CAIS` | `>= 90` | 120 s | AVISO |
| `SATURACAO_PREVISTA` | EVENTO | `previsao.risco_saturacao` | `TIPO:CAIS` | — | 0 | AVISO |
| `CONFLITO_CAIS` | EVENTO | `alocacao.CONFLITO` | — | — | 0 | CRITICO |
| `SEM_ESPACO` | EVENTO | `alocacao.SEM_ESPACO` | — | — | 0 | CRITICO |
| `FONTE_INDISPONIVEL` | EVENTO | `estado.sync.INDISPONIVEL` | — | — | 0 | AVISO |
| `ESCALAS_INDISPONIVEIS` | EVENTO | `anomalia.FONTE_INDISPONIVEL.ESCALAS` | — | — | 0 | AVISO |
| `ANOMALIAS_ELEVADAS` | LIMIAR | `anomalias` | `TERMINAL` | `> 50` | 0 | INFO |

### Avaliação
- Regras LIMIAR: no fim de cada ciclo de indicadores; a condição tem de se verificar durante `duracao_s` seguidos (memória do "desde quando"). `referencia = <ambito>`.
- Regras EVENTO: ao receber a mensagem correspondente (`alocacoes` CONFLITO/SEM_ESPACO → `referencia = ESPACO:<id>` ou `SERVICO:<id>`; `previsoes` com algum ponto em risco; `estado` com `sync_status` INDISPONIVEL → `referencia = ESPACO:<id>`; `anomalias` FONTE_INDISPONIVEL com `fonte_id` ESCALAS).
- **Sem repetições**: só um alerta ATIVO ou RECONHECIDO por `(regra_id, referencia)`.
- Resolução automática (→ RESOLVIDO): LIMIAR quando a condição deixa de se verificar; `FONTE_INDISPONIVEL` quando o espaço volta a SINCRONIZADO; `CONFLITO_CAIS` quando chega uma `DECISAO` ou um `TERMINO` para esse espaço; `SATURACAO_PREVISTA` quando a previsão deixa de ter risco.
- Cada criação ou mudança: `indicadores.gravar_alerta` / `atualizar_alerta` e publica `Alerta` em `alertas` (chave `alerta_id`). Título e descrição em português, legíveis (ex.: "Conflito no CAIS03" / "CAIS03 ocupado para além do previsto; chegada de S011 às 10:42").

### Comandos (`gestor.Servir`, grupo `c6-gestao-indicadores`; prefixos `regras.`, `alertas.`, `indicadores.`, `exportacao.`)
| Comando | Efeito |
|---|---|
| `regras.listar` | regras na última versão |
| `regras.gravar{regra, versao_esperada}` | nova linha com `versao+1` (nunca altera versões antigas); valida operador/limiar para LIMIAR |
| `alertas.reconhecer{alerta_id}` | ATIVO → RECONHECIDO com utilizador e hora |
| `indicadores.listar_anomalias` | T33 |

## Testes
Cada regra dispara no caso certo; duração mínima respeitada; sem duplicados; resolução automática; nova versão de regra usada no ciclo seguinte; reconhecer duas vezes → `CONFLITO`.

## Verificação
```bash
make reset   # para correr o 15_regras_iniciais.sql
go test ./cmd/c6-gestao-indicadores/... -run 'Regra|Alerta' -v
bash scripts/kafka.sh ler alertas      # com o cenário demo: CONFLITO_CAIS e FONTE_INDISPONIVEL
```
