# T26 — C4 Alocação: motor de atribuição

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T14, T18, T21, T17 (padrão das operações) | C4 (P4: O2.1.2.c, O2.1.2.d) + `internal/alocacao` | RNF06, RNF09 |

## Objetivo
Atribuir a cada chegada prevista um cais compatível e livre, com uma heurística simples e documentada. A lógica fica em **funções puras** em `internal/alocacao`, para o C7 (simulação) usar exatamente as mesmas regras.

## Ficheiros
```
internal/alocacao/modelo.go        tipos
internal/alocacao/escolha.go       Compativel, Escolher (+ _test)
cmd/c4-alocacao/main.go
cmd/c4-alocacao/memoria.go         topologia, estado, escalas, atribuições em memória
cmd/c4-alocacao/ciclo.go           temporizador e ciclo de atribuição
cmd/c9-acesso-dados/operacoes_alocacao.go   (+ testes de integração)
internal/acessobd/tipos_alocacao.go
```

## Especificação

### `internal/alocacao` (sem Kafka, sem BD, sem `time.Now`)
```go
type Espaco struct { ID string; Tipo mensagens.TipoEspaco; ComprimentoMax float64; Tipos []mensagens.TipoViatura; Operacional mensagens.EstadoOperacional }
type Pedido struct { ServicoID string; TipoViatura mensagens.TipoViatura; Comprimento float64; Preferido string; Inicio, Fim time.Time }
type Reserva struct { AtribuicaoID, EspacoID string; Inicio, Fim time.Time; Estado mensagens.EstadoAtribuicao }
type Ocupacao struct { EspacoID string; Ocupado bool }
const Margem = 3 * time.Minute     // folga entre reservas do mesmo cais (era 5m: ver nota abaixo)

func Compativel(e Espaco, p Pedido) bool        // CAIS, ATIVO, tipo aceite, comprimento <= máximo
func Livre(e Espaco, p Pedido, reservas []Reserva, agora time.Time, ocup map[string]bool) bool
// sem reserva PROPOSTA/ATIVA/EM_CURSO que se sobreponha a [Inicio-Margem, Fim+Margem];
// e, se Inicio <= agora+Margem, o espaço não pode estar ocupado agora.
func Escolher(p Pedido, espacos []Espaco, reservas []Reserva, ocup map[string]bool, agora time.Time, excluir map[string]bool) (espacoID string, ok bool)
// 1) o Preferido, se compatível, livre e não excluído;
// 2) senão, entre os compatíveis e livres, o de menor (ComprimentoMax - Comprimento); empate → menor ID.
```
Determinismo: ordena sempre por ID antes de iterar.

> **Nota (2026-12-29):** com `Margem` = 5 min, o S011 não fica no CAIS03, porque no `cenarios/demo.json` a partida prevista de S010 (4 min) e a chegada de S011 (8 min) distam só 4 min. Sem isso, o conflito da demonstração não acontece. Passou a 3 min.

### Memória do C4
- Topologia: `CarregarAteAoFim(configuracao)` e depois segue (fechar um cais tem efeito imediato: RNF09).
- Estado: `estado` desde o fim + `estado.obter_espacos` (via C9) no arranque.
- Escalas: consome `escalas` com grupo `c4-alocacao`; cada escala → `alocacao.gravar_escala` (*upsert*) e memória. No arranque: `alocacao.listar_escalas{desde: agora-2h}`.
- Atribuições: `alocacao.listar_atribuicoes{estados: [PROPOSTA, ATIVA, EM_CURSO]}` no arranque.

### Ciclo de atribuição (temporizador `PERIODO_ALOCACAO`, 15 s)
Para cada escala com `chegada_prevista ∈ [agora, agora + HORIZONTE_ALOCACAO]` (omissão 30m; demo 10m) e **sem** atribuição PROPOSTA/ATIVA/EM_CURSO:
1. `Escolher(...)`.
2. Encontrou → cria `Atribuicao{estado: ATIVA, decidido_por: "SISTEMA", motivo: "preferido" | "melhor ajuste", inicio/fim = chegada/partida previstas}` → `alocacao.gravar_atribuicao` → memória → publica `EventoAlocacao{tipo: ATRIBUICAO}` (chave `espaco_id`).
3. Não encontrou → publica `EventoAlocacao{tipo: SEM_ESPACO, servico_id, descricao}` **uma vez** por serviço (até a situação mudar).
Ordem de tratamento: por `chegada_prevista`, depois `servico_id`.

### Operações C9 (`operacoes_alocacao.go`)
`alocacao.gravar_escala`, `alocacao.listar_escalas{desde, ate}`, `alocacao.gravar_atribuicao` (INSERT; existe → `DUPLICADO`), `alocacao.atualizar_atribuicao{atribuicao_id, estado, estado_esperado, ocupado_desde?, motivo?, decidido_por?, decidido_em?}` (`WHERE estado = estado_esperado`; 0 linhas → `CONFLITO`), `alocacao.listar_atribuicoes{estados, desde?}`.

## Testes
`escolha_test.go`: compatibilidade (tipo, comprimento, FECHADO); preferido livre → preferido; preferido ocupado → melhor ajuste; empate → menor ID; sobreposição com margem; nenhum → `ok=false`. Ciclo com dependências falsas e `relogio.Falso`: a escala do cenário demo gera S010→CAIS03 e S011→CAIS03 (sem sobreposição prevista, porque o atraso não está na escala).

## Verificação
```bash
go test ./internal/alocacao/... ./cmd/c4-alocacao/... -race
make reset && go test -tags=integracao ./cmd/c9-acesso-dados/... -run Alocacao
# integrado com o cenário demo:
bash scripts/kafka.sh ler alocacoes | grep ATRIBUICAO
```
No fim, retira o perfil `servicos` do `c4-alocacao`.
