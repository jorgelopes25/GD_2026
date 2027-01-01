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

### Notas da implementação (2026-12-29)
- **Fontes dos acontecimentos:** um grupo próprio (`c6-alertas`) em `alocacoes`, `previsoes`, `estado`, `anomalias` e `escalas`. Um grupo novo começa no fim dos tópicos (`kafka.DesdeOFim` com `ComGrupo`, alteração em `internal/kafka`), para não reavaliar a história toda no primeiro arranque; depois de um reinício, continua onde ficou. Os alertas abertos e as regras vêm do C9 no arranque, por isso não se repetem.
- **Vários prefixos:** `gestor.ServirPrefixos` (novo em `internal/gestor`; o `Servir` passa a chamá-lo com um só prefixo). O C6 responde a `indicadores.`, `regras.` e `alertas.`.
- **Resoluções acrescentadas:**
  - `CONFLITO_CAIS` também se resolve quando o cais fica LIVRE. Uma proposta cancelada porque "o conflito resolveu-se" publica a DECISAO sobre o cais proposto, e o alerta do cais em conflito ficava aberto.
  - `SEM_ESPACO` resolve-se com a ATRIBUICAO, ou com a DECISAO que põe ATIVA uma atribuição desse serviço.
  - `ESCALAS_INDISPONIVEIS` resolve-se com a próxima mensagem em `escalas`.
- **Métricas EVENTO:** as anomalias com fonte dão `anomalia.<MOTIVO>.<fonte_id>`, com referência `FONTE:<fonte_id>`. Uma regra LIMIAR com `ambito` nulo vê todos os âmbitos do indicador; a referência fica igual ao âmbito.
- **Regra desativada:** os seus alertas LIMIAR resolvem-se no ciclo seguinte. Os EVENTO ficam até à sua resolução, porque um acontecimento que resolve fecha os alertas de uma regra inativa.
- **`regras.gravar`:** aceita `versao_esperada` ao lado da regra ou dentro dela (o C0 põe o corpo em `regra`). Numa regra nova é 0 por omissão. Editar (`PUT /api/regras/{id}`) exige-a, e uma versão desatualizada dá CONFLITO. `ativa` é verdadeira por omissão; `regra_id` tem 1 a 64 caracteres A-Z, 0-9 e `_`.
- **Operações do C9:** ficam num ficheiro próprio, `operacoes_alertas.go`: `listar_regras`, `gravar_regra` (`FOR UPDATE` na versão), `gravar_alerta`, `atualizar_alerta` (só a partir do estado esperado: CONFLITO ou NAO_ENCONTRADO) e `listar_alertas_abertos`.
- **O "desde quando" das regras LIMIAR** fica só em memória: depois de um reinício, a duração conta de novo.
- **Mudanças por publicar:** uma mudança gravada no C9 cuja publicação falhou fica numa fila e publica-se antes da mensagem ou do ciclo seguintes.
- **`15_regras_iniciais.sql`** começa com `SET NAMES utf8mb4`: sem isso, o cliente `mysql` gravava os nomes com acentos mal codificados.

## Testes
Cada regra dispara no caso certo; duração mínima respeitada; sem duplicados; resolução automática; nova versão de regra usada no ciclo seguinte; reconhecer duas vezes → `CONFLITO`.

## Verificação
```bash
make reset   # para correr o 15_regras_iniciais.sql
go test ./cmd/c6-gestao-indicadores/... -run 'Regra|Alerta' -v
bash scripts/kafka.sh ler alertas      # com o cenário demo: CONFLITO_CAIS e FONTE_INDISPONIVEL
```
