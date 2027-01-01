# T27 — C4: conflitos, realocação e libertação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T26, T22 (`internal/gestor`) | C4 (O2.2.1.c, O2.2.2.c, O2.1.2.i) | RNF06 |

## Objetivo
É o coração do cenário de demonstração (passos 3–5): detetar que um cais continua ocupado para além do previsto quando há uma chegada atribuída a ele, propor um cais alternativo, deixar o Gestor decidir e registar a decisão. Também acompanhar o início e o fim de cada atribuição com os eventos de estado.

## Ficheiros
```
internal/alocacao/conflitos.go (+ _test)     DetetarConflitos (pura)
cmd/c4-alocacao/acompanhamento.go (+ _test)  reação a mudanças de estado
cmd/c4-alocacao/realocacao.go (+ _test)
cmd/c4-alocacao/comandos.go                  alocacao.* via gestor.Servir
```

## Especificação

### Acompanhamento (a cada `EstadoEspacoMsg`)
- Espaço passa a `OCUPADO` e existe atribuição `ATIVA` nesse espaço com `inicio_previsto - TOLERANCIA_CHEGADA <= agora <= fim_previsto` (tolerância 15m) → `EM_CURSO`, `ocupado_desde = agora`; publica `INICIO`.
- Espaço passa a `LIVRE` e existe atribuição `EM_CURSO` nesse espaço → `TERMINADA`; publica `TERMINO`.
- **Fim da reserva com presença física** (Tabela 4.5): no ciclo, atribuição `EM_CURSO` com `fim_previsto < agora` → `TERMINADA` com `motivo: "FIM_RESERVA_COM_PRESENCA"`; o espaço **continua ocupado** (o C4 nunca altera o estado físico); publica `TERMINO`.
- **Reserva sem chegada** (acrescentado na implementação): no ciclo, atribuição `ATIVA` com `fim_previsto < agora` → `CANCELADA` com `motivo: "SEM_CHEGADA"`, `decidido_por: SISTEMA`; publica `DECISAO`. Sem isto, uma atribuição de um serviço que não apareceu ficava ATIVA para sempre e o serviço não voltava a receber cais.

### Deteção de conflitos (pura, no ciclo, depois da atribuição)
```go
type Conflito struct { Atribuicao Reserva; EspacoID string; Motivo string }
// Uma atribuição ATIVA A no espaço E é conflito se A.Inicio <= agora+horizonte e E está OCUPADO agora
// e nenhuma atribuição EM_CURSO em E cobre agora (ou seja: ocupação sem reserva, ou reserva já terminada por fim de prazo).
func DetetarConflitos(agora time.Time, horizonte time.Duration, reservas []Reserva, ocup map[string]bool) []Conflito
```

### Realocação
Para cada conflito ainda sem proposta aberta:
1. `EscolherRealocacao(pedido de A, E, ..., excluir = cais rejeitados para A nos últimos 10 min)`: primeiro um cais equivalente a E (mesma zona, comprimento máximo e tipos de viatura), senão a regra de `Escolher`; E fica sempre excluído. Com `Escolher` sozinho a demo propunha o CAIS07 (13 m, menor folga) em vez do CAIS04 (igual ao CAIS03). O horizonte de conflito é `HORIZONTE_CONFLITO` (omissão 5m).
2. Publica `EventoAlocacao{tipo: CONFLITO, espaco_id: E, servico_id, descricao: "CAIS03 ocupado para além do previsto; chegada de S011 às 10:42"}` (o C6 transforma-o em alerta).
3. Encontrou E' → cria `Atribuicao{estado: PROPOSTA, espaco_id: E', substitui_id: A.id, decidido_por: "SISTEMA", motivo: "conflito em E"}`; publica `PROPOSTA_REALOCACAO`. Não encontrou → publica `SEM_ESPACO`.
4. Se o conflito desaparecer antes da decisão (E ficou livre), a proposta passa a `CANCELADA` com `motivo: "conflito resolvido"` e publica `DECISAO`.

### Comandos do Gestor (`gestor.Servir`, grupo `c4-alocacao-comandos`, prefixo `alocacao.`)
> Grupo próprio, separado do grupo `c4-alocacao` das escalas, para que os rebalanceamentos de um consumidor não mexam no outro.
| Comando | Efeito |
|---|---|
| `alocacao.confirmar_realocacao{atribuicao_id}` | numa sequência: proposta PROPOSTA→ATIVA (`decidido_por` = utilizador, `decidido_em`), original ATIVA→REALOCADA; publica `DECISAO` com as duas. Proposta já não PROPOSTA → `CONFLITO`. |
| `alocacao.rejeitar_realocacao{atribuicao_id, motivo?}` | proposta → CANCELADA (`decidido_por` = utilizador); guarda o cais em "rejeitados" 10 min; publica `DECISAO`. |
| `alocacao.listar{estados?}` | lista atribuições (para depuração) |
`confirmar` usa uma operação C9 nova `alocacao.confirmar_realocacao{proposta_id, original_id, utilizador, agora}` que faz os dois `UPDATE` **na mesma transação** com verificação de estado (RNF06).

### Interface com o condutor (O2.1.2.i)
Sem código novo no C4: a projeção `ATRIBUICAO` no C0 e a página `/condutor` (T25) mostram o cais atual do serviço. Documenta isto num comentário em `realocacao.go`.

## Testes
- `DetetarConflitos`: cenário demo aos minutos 5, 7 e 8 (S010 EM_CURSO terminou por prazo aos 4; CAIS03 ocupado; S011 ATIVA no CAIS03 com início aos 8) → conflito a partir do momento em que entra no horizonte.
- Realocação: propõe CAIS04; confirmar → S011 ATIVA no CAIS04 e a original REALOCADA; confirmar duas vezes → a segunda `CONFLITO`; rejeitar → nova proposta não volta a sugerir CAIS04 durante 10 min.
- Acompanhamento: OCUPADO → EM_CURSO; LIVRE → TERMINADA.

## Verificação
```bash
go test ./internal/alocacao/... ./cmd/c4-alocacao/... -race
# cenário demo completo (com C0 e web): passos 3–5 da secção 10 do contexto
bash scripts/kafka.sh ler alocacoes | grep -E 'CONFLITO|PROPOSTA_REALOCACAO|DECISAO'
docker compose exec mysql-operacional sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "SELECT servico_id, espaco_id, estado, decidido_por FROM alocacao.atribuicao WHERE servico_id IN (\"S010\",\"S011\")"'
```
