# T12 — C1: filtro de validação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T11; T21 para o inventário real (para testar antes, publica a topologia com o utilitário descrito abaixo) | C1 (O1.1.1.c, O1.2.1.c) | RNF02 |

## Objetivo
Garantir que **nenhum evento altera o estado sem passar pela validação** (Tabela 16): estrutura, valores, tempo, fonte conhecida e ativa, coerência fonte↔espaço e tipo de evento compatível com a fonte. Os rejeitados vão para `anomalias` com o motivo.

## Ficheiros
```
cmd/c1-aquisicao/inventario.go     inventário de fontes e espaços a partir de `configuracao`
cmd/c1-aquisicao/validador.go      filtro de validação (substitui o de passagem da T11)
cmd/c1-aquisicao/validador_test.go
cmd/publicar-topologia/main.go     utilitário: lê dados/topologia_referencia.json e publica em `configuracao` (só para desenvolvimento antes do C3)
```

## Especificação

### Inventário
```go
type Inventario struct { mu sync.RWMutex; fontes map[string]mensagens.Fonte; espacos map[string]mensagens.Espaco }
func (i *Inventario) Aplicar(e mensagens.ElementoConfiguracao) error   // respeita versao: ignora versões <= à atual; removido=true apaga
func (i *Inventario) Fonte(id string) (mensagens.Fonte, bool)
func (i *Inventario) FontePorExterno(id string) (mensagens.Fonte, bool)  // para a T10
func (i *Inventario) Espaco(id string) (mensagens.Espaco, bool)
```
No arranque: `kafka.CarregarAteAoFim(configuracao)` → `Aplicar` cada elemento → `MarcarPronto()`. Depois, um consumidor `ComPosicoes(<posições finais>)` continua a aplicar alterações em tempo real (RNF09: sem reinício). Se o inventário estiver vazio ao fim do carregamento, regista `WARN` e continua (todas as fontes serão desconhecidas).

### Regras, por esta ordem (a primeira que falha define o motivo)
| # | Regra | Motivo |
|---|---|---|
| 1 | JSON válido para `EventoFisico` | `JSON_INVALIDO` |
| 2 | `EventoFisico.Validar()` (campos obrigatórios, enums, coerência tipo/estado; T03) | `CAMPO_EM_FALTA` ou `VALOR_INVALIDO` |
| 3 | `len(evento_id) <= 64`, IDs só com `[A-Za-z0-9_.:-]` | `VALOR_INVALIDO` |
| 4 | `timestamp <= recebido_em + TOLERANCIA_FUTURO` (2 s) | `TIMESTAMP_FUTURO` |
| 5 | `timestamp >= recebido_em - IDADE_MAXIMA` (24 h) | `TIMESTAMP_ANTIGO` |
| 6 | fonte existe no inventário | `SENSOR_DESCONHECIDO` |
| 7 | fonte `ativa` | `FONTE_INATIVA` |
| 8 | `fonte.espaco_id == evento.espaco_id` | `ESPACO_INCOERENTE` |
| 9 | `SENSOR_VAGA` → só `OCUPACAO`/`LIBERTACAO`; `CANCELA` e `GPS` → só `ENTRADA`/`SAIDA` | `TIPO_INCOMPATIVEL` |

Depois de válido: se `estado` vier vazio, preenche-o (`OCUPACAO`→`OCUPADO`, `LIBERTACAO`→`LIVRE`); preenche `validado_em`.

A anomalia leva `detalhe` legível (ex.: `"campo em falta: espaco_id"`), `payload_original` = `Bruto` (se não for JSON válido, guarda-o como string JSON), e os IDs que se conseguiram extrair.

### Implementação
- Função pura `Validar(bruto []byte, recebidoEm time.Time, inv *Inventario, cfg ConfigValidacao) (*mensagens.EventoValidado, *mensagens.Anomalia)`; o filtro só a chama.
- Configuração: `TOLERANCIA_FUTURO` (2s), `IDADE_MAXIMA` (24h).
- Contadores: `validos`, `rejeitados_<motivo>`.

### `cmd/publicar-topologia`
Lê `dados/topologia_referencia.json` com `internal/dadosref` e publica cada elemento em `configuracao` (`versao: 1`, chave `ChaveConfiguracao`). Avisa no topo que é só para desenvolvimento e que, em operação, quem publica é o C3.

## Testes (tabela, um caso por linha)
Válido; cada uma das 9 regras a falhar; estado vazio preenchido; atualização do inventário em tempo real (fonte desativada → próximo evento `FONTE_INATIVA`); versão antiga ignorada. Correspondência com a Tabela 4.5 do relatório: "evento inválido" e "sensor desconhecido".

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -run Valid -v
go run ./cmd/publicar-topologia
PORTA_SAUDE=8001 go run ./cmd/c1-aquisicao &
curl -s -X POST localhost:8081/eventos -d '{"evento_id":"X1","fonte_id":"SENSOR-FANTASMA","espaco_id":"CAIS02","tipo_evento":"OCUPACAO","timestamp":"'$(date -u +%FT%TZ)'"}'
bash scripts/kafka.sh ler anomalias | grep SENSOR_DESCONHECIDO
```
