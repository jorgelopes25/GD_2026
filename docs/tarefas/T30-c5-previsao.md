# T30 — C5 Previsão de lotação (modelo simples)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T14, T18, T21 | C5 (P5: O1.3.c, O1.3.d) | RNF01 |

## Objetivo
Prever a ocupação dos cais a 15, 30 e 60 minutos a partir do estado atual e da escala horária, assinalar o risco de saturação e publicar o resultado. Modelo deliberadamente simples e explicável; um modelo histórico fica para depois do MVP.

## Ficheiros
```
cmd/c5-previsao/main.go
cmd/c5-previsao/modelo.go (+ _test)        função pura
cmd/c9-acesso-dados/operacoes_previsao.go
docs/modelo_previsao.md
```

## Especificação

### Modelo (puro)
```go
type Entrada struct {
    Agora      time.Time
    Capacidade int                         // n.º de cais ATIVOS
    Ocupados   map[string]bool             // cais ocupados agora
    Escalas    []mensagens.Escala
    Presentes  map[string]string           // servico_id → cais, para serviços já presentes (das atribuições EM_CURSO, se disponíveis; senão vazio)
}
func Prever(e Entrada, horizontes []time.Duration, limiar float64) []mensagens.PontoPrevisao
```
Para cada horizonte `h`:
`prevista = ocupados_agora + #{escalas com agora < chegada <= agora+h} − #{escalas de serviços presentes com agora < partida <= agora+h}`, limitada a `[0, Capacidade]`.
`taxa = prevista / Capacidade`; `risco_saturacao = taxa >= limiar`.
Sem conhecimento dos presentes (lista vazia), as partidas contam para escalas com `chegada <= agora < partida`. Documenta a hipótese e as limitações (não modela atrasos) em `docs/modelo_previsao.md`.

### Serviço
- Memória: topologia (`configuracao`), estado dos cais (`estado`), escalas (`escalas`, grupo `c5-previsao`, mais `alocacao.listar_escalas` no arranque).
- Opcional: consome `alocacoes` para saber os presentes (`EM_CURSO`).
- Temporizador `PERIODO_PREVISAO` (60s; demo 30s), `HORIZONTES` (`15m,30m,60m`), `LIMIAR_SATURACAO` (0.9).
- Cada ciclo: `Prever` → `previsao.gravar{calculada_em, horizonte_min (o maior), resultado JSON}` → publica `Previsao{tipo_espaco: CAIS}` (chave `TIPO:CAIS`).
- O cálculo corre num *goroutine* próprio sobre uma cópia dos dados (não bloqueia o consumo: RNF01).

## Testes
Exemplo numérico à mão: 12 cais, 5 ocupados, 4 chegadas em 15 min, 2 partidas → 7 (58%); com 12 chegadas → 12 limitado, risco `true`. Horizontes ordenados.

## Verificação
```bash
go test ./cmd/c5-previsao/... -v
bash scripts/kafka.sh ler previsoes
```
No fim, retira o perfil `servicos` do `c5-previsao`.
