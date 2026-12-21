# T35 — C7 Simulação isolada e reproduzível

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP+ | G | T26 (`internal/alocacao`), T05, T22 (`internal/gestor`) | C7 (P7: O4.1.1.c/d, O4.1.2.c/d, O4.2.1.c/d, O4.2.2.c) | RNF10, RNF11 |

## Objetivo
Permitir ao Gestor avaliar cenários "e se" (mais chegadas, cais fechados, atrasos) partindo de uma fotografia do terminal, **sem nunca alterar o estado real**, e obtendo sempre os mesmos resultados com a mesma semente.

## Ficheiros
```
cmd/c7-simulacao/main.go
cmd/c7-simulacao/fotografia.go (+ _test)   O4.1.2.c Construtor do Cenário de Referência
cmd/c7-simulacao/motor.go (+ _test)        O4.2.1.c Motor de Simulação (eventos discretos)
cmd/c7-simulacao/comparador.go (+ _test)   O4.2.2.c
cmd/c7-simulacao/repositorio.go            SQL direto à instância de simulação
cmd/c7-simulacao/comandos.go               simulacao.*
```

## Especificação

### Isolamento (RNF10) — verificável
- O C7 usa **só** `MYSQL_DSN_SIMULACAO` (utilizador `c7`). Não importa `internal/acessobd`. Teste `TestSemAcessoOperacional` que analisa os *imports* do pacote e falha se encontrar `internal/acessobd`.
- Kafka: lê `configuracao`, `estado`, `escalas`; publica **apenas** em `simulacao-resultados` e `respostas-gestor`. Um `kafka.Produtor` embrulhado (`produtorRestrito`) recusa qualquer outro tópico com erro.

### Fotografia (`simulacao.criar_referencia{nome}`)
Lê com `CarregarAteAoFim`: topologia (`configuracao`), último estado por espaço (`estado`), escalas das próximas 24 h (`escalas`). Grava `cenario_referencia{fotografia, posicoes_lidas}` (posições finais lidas = versão dos dados, RNF11).

### Cenário (`simulacao.criar_cenario`)
`{nome, referencia_id, semente, parametros: {duracao: "4h", multiplicador_chegadas: 1.5, espacos_fechados: ["CAIS02"], atraso_partida_medio: "5m", atraso_partida_prob: 0.2}}` → `cenario` com `estado: CRIADO`, `versao` 1 (alterar parâmetros cria versão nova).

### Motor (`simulacao.executar{cenario_id}`)
- Relógio virtual a partir do instante da fotografia; fila de prioridade de eventos (`container/heap`) ordenada por (instante, sequência).
- Chegadas = escalas da fotografia + chegadas extra geradas pelo `multiplicador` (Poisson sobre a distribuição horária das escalas), com `rand.New(rand.NewPCG(semente, 0))` como **única** fonte de aleatoriedade.
- Em cada chegada: `alocacao.Escolher` (as mesmas regras do C4), com os `espacos_fechados` como FECHADO. Sem espaço → espera em fila e tenta de minuto a minuto (máx. 30 min; depois conta como "não servido").
- Partidas com atraso aleatório segundo os parâmetros.
- Métricas: `servidos`, `nao_servidos`, `pct_no_preferido`, `espera_media_min`, `espera_max_min`, `ocupacao_max_pct`, `ocupacao_media_pct`, `conflitos`.
- Resultado → `resultado{cenario_id, posicoes_lidas, resultados}`; `estado: CONCLUIDO`; publica `ResultadoSimulacao`.

### Comparação (`simulacao.comparar{cenario_a, cenario_b}`)
Diferença absoluta e percentual de cada métrica; também incluída em `ResultadoSimulacao.comparacao` quando o cenário tem uma referência neutra (multiplicador 1, sem fechos) executada.

### Comandos
`simulacao.criar_referencia`, `simulacao.criar_cenario`, `simulacao.executar` (corre num *goroutine*; responde logo `{estado: EM_EXECUCAO}`), `simulacao.listar`, `simulacao.obter{cenario_id}`, `simulacao.comparar`.

## Testes
- **RNF11**: executar o mesmo cenário duas vezes → `resultados` JSON idênticos byte a byte; semente diferente → diferentes.
- **RNF10**: `TestSemAcessoOperacional`; `produtorRestrito` recusa `estado`.
- Motor: com 1 cais e 2 chegadas sobrepostas → 1 espera.
- Integração: antes e depois de executar uma simulação, `scripts/comparar_estado.sh` (T19) dá o mesmo resultado.

## Verificação
```bash
go test ./cmd/c7-simulacao/... -race
# via web (#simulacao) ou curl: criar referência, cenário, executar 2×, comparar
```
No fim, retira o perfil `servicos` do `c7-simulacao`.
