# T24 — C0: modelo de leitura (projeções) e difusão em tempo real

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T18, T17 (`leitura.*`), T22 | C0 | RNF01, RNF03 |

## Objetivo
O C0 mantém a sua própria vista de leitura (CQRS): consome os tópicos de resultado, guarda-os em memória para responder depressa, persiste-os no esquema `leitura` (via C9) para sobreviver a reinícios e envia as alterações para o browser por SSE. As consultas do Gestor nunca tocam no caminho de escrita do estado.

## Ficheiros
```
cmd/c0-gateway/projecoes.go (+ _test)
cmd/c0-gateway/persistencia_projecoes.go
```

## Especificação

### Tipos de projeção
| Tipo | Tópico | Chave da projeção | Regra |
|---|---|---|---|
| `ESPACO` | `estado` (`estado_espaco`) | `espaco_id` | substitui |
| `PARQUE` | `estado` (`estado_parque`) | `parque_id` | substitui |
| `CONFIGURACAO` | `configuracao` | chave Kafka | substitui; `removido` → apaga |
| `ATRIBUICAO` | `alocacoes` (eventos com `atribuicao`) | `atribuicao_id` | substitui; mantém TERMINADA/REALOCADA/CANCELADA só 24 h |
| `ALERTA` | `alertas` | `alerta_id` | substitui; RESOLVIDO mantido 24 h |
| `PREVISAO` | `previsoes` | `tipo_espaco` | substitui |
| `INDICADOR` | `indicadores` | `nome|ambito` | substitui |
| `SIMULACAO` | `simulacao-resultados` | `cenario_id` | substitui |

```go
type Projecoes struct{ mu sync.RWMutex; dados map[string]map[string]json.RawMessage }
func (p *Projecoes) Aplicar(m kafka.Mensagem) (tipo, chave string, mudou bool, err error)
func (p *Projecoes) Listar(tipo string) []json.RawMessage     // ordenado por chave
func (p *Projecoes) Obter(tipo, chave string) (json.RawMessage, bool)
```

### Ciclo
1. Arranque: `leitura.carregar(todos os tipos)` → memória + posições. Se a projeção `ESPACO` estiver vazia (primeira vez), consome tudo desde o início.
2. Consumidor `ComPosicoes` nos 6 tópicos.
3. Cada mensagem → `Aplicar` → se mudou, `Difusor.Publicar(tipo, dados)` (SSE) e acumula para persistir.
4. Persistência em lote: a cada 1 s ou 200 alterações, `leitura.aplicar_projecoes` com as alterações e as posições. Se o C9 falhar, mantém em memória e tenta de novo (a memória continua a servir as leituras: RNF03).
5. Limpeza horária das projeções terminadas há mais de 24 h.

Nota: o C0 é uma única instância (projeção em memória). Documenta-o no código.

## Testes
`Aplicar` para cada tipo; `removido`; lote persiste posições certas; com o C9 falso a falhar, as leituras continuam a funcionar e a persistência recupera depois.

## Verificação
```bash
go test ./cmd/c0-gateway/... -run Projec -v
# integrado: simulador + C1 + C2 + C9 + C0
curl -s -b /tmp/c localhost:8080/api/estado | jq '.espacos | length'      # 54
curl -sN -b /tmp/c localhost:8080/api/stream | head -5                    # eventos ESPACO a chegar
docker compose restart c0-gateway && sleep 5 && curl -s -b /tmp/c localhost:8080/api/estado | jq '.espacos | length'   # 54 logo
```
No fim, retira o perfil `servicos` do `c0-gateway`.
