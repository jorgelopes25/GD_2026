# T07 — Topologia de referência, escala e cenário de demonstração (dados fictícios)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T03, T05 | dados de teste | — |

## Objetivo
Criar os ficheiros de dados que o C3 carrega e que o simulador usa. Os identificadores têm de ser **os mesmos** em todos os ficheiros.

## Ficheiros a criar
- `dados/LEIA-ME.md` — "Dados fictícios inspirados num terminal de autocarros; não correspondem ao CCTB real."
- `dados/topologia_referencia.json`
- `dados/escala_exemplo.csv` — um dia completo (para cargas e previsão)
- `cenarios/demo.json` — o cenário de demonstração (secção 10 do contexto)
- `internal/dadosref/dadosref.go` (+ `_test.go`) — leitura e validação dos dois formatos, partilhada por C3 e simulador

## Especificação

### `topologia_referencia.json`
```json
{
  "parque": { "parque_id": "CCTB", "designacao": "Terminal de referência (fictício)", "capacidade_viaturas": 60 },
  "espacos": [ { "espaco_id": "CAIS01", "tipo": "CAIS", "designacao": "Cais 1", "zona": "NORTE",
                 "capacidade": 1, "comprimento_max_m": 15.0,
                 "tipos_viatura": ["URBANO","INTERURBANO","TURISMO"], "estado_operacional": "ATIVO" } ],
  "fontes":    [ { "fonte_id": "SENSOR-CAIS01", "tipo_fonte": "SENSOR_VAGA", "espaco_id": "CAIS01", "ativa": true } ],
  "atuadores": [ { "atuador_id": "SINAL-CAIS01", "tipo": "SINALIZACAO", "espaco_id": "CAIS01", "ativo": true } ],
  "vias": []
}
```
Conteúdo:
- **12 cais**: `CAIS01`–`CAIS04` (NORTE, 15 m, URBANO/INTERURBANO/TURISMO); `CAIS05`–`CAIS08` (NORTE, 13 m, URBANO/MINI); `CAIS09`–`CAIS10` (SUL, 19 m, ARTICULADO/URBANO); `CAIS11`–`CAIS12` (SUL, 9 m, MINI).
- **40 lugares** de estacionamento: `LUG001`–`LUG040` (zona PARQUE, 15 m, todos os tipos exceto ARTICULADO; `LUG031`–`LUG040` com 19 m e todos os tipos).
- **2 acessos**: `ACESSO-N`, `ACESSO-S` (tipo ACESSO, capacidade 1, sem comprimento).
- **Fontes**: `SENSOR-<espaco>` (SENSOR_VAGA) para cada cais e lugar; `CANCELA-N` e `CANCELA-S` (CANCELA) nos acessos.
- **Atuadores**: `SINAL-CAIS01`…`SINAL-CAIS12`.
- Gera a lista com um pequeno programa Go em `internal/dadosref/gerar_test.go` (teste com `-run TestGerarTopologia -gerar`) ou escreve-a à mão, mas o ficheiro final fica no repositório.

### `escala_exemplo.csv`
Cabeçalho exato:
```
servico_id,viatura_id,tipo_viatura,comprimento_m,espaco_preferido,chegada_offset,partida_offset
```
`chegada_offset` e `partida_offset` são durações Go relativas ao início do cenário (`7h05m`). `viatura_id` vazio é permitido. Um dia: ~180 serviços entre `6h` e `23h`, com picos às 8h e às 18h, permanências de 5–20 min em cais, tipos compatíveis com o `espaco_preferido`.

### `cenarios/demo.json`
```json
{
  "nome": "demo",
  "descricao": "Conflito no CAIS03 com realocação para o CAIS04 (secção 5.5 do relatório)",
  "duracao": "15m",
  "heartbeat": "30s",
  "ocupacao_inicial": { "LUG001": "OCUPADO", "LUG002": "OCUPADO", "CAIS05": "OCUPADO" },
  "lugares_aleatorios": { "chegadas_por_hora": 30, "permanencia_min": "3m", "permanencia_max": "10m" },
  "servicos": [
    { "servico_id": "S010", "tipo_viatura": "URBANO", "comprimento_m": 12, "espaco_preferido": "CAIS03",
      "chegada_offset": "1m", "partida_offset": "4m", "atraso_partida": "10m" },
    { "servico_id": "S011", "tipo_viatura": "URBANO", "comprimento_m": 12, "espaco_preferido": "CAIS03",
      "chegada_offset": "8m", "partida_offset": "12m" }
  ],
  "falhas": {
    "duplicados_pct": 5, "fora_de_ordem_pct": 5, "invalidos_pct": 2,
    "sensor_desconhecido": [ { "fonte_id": "SENSOR-FANTASMA", "espaco_id": "CAIS02", "em": "2m" } ],
    "falha_fonte": [ { "fonte_id": "SENSOR-LUG007", "desde": "3m" } ]
  }
}
```
Acrescenta mais 6–10 serviços nos cais 1, 2, 5–12 durante os 15 minutos, para o mapa ter movimento, sem tocar no CAIS03 e no CAIS04 entre os minutos 7 e 13 (o CAIS04 tem de estar livre para ser a alternativa).

### `internal/dadosref`
```go
type Topologia struct { Parque mensagens.Parque; Espacos []mensagens.Espaco; Fontes []mensagens.Fonte; Atuadores []mensagens.Atuador; Vias []Via }
func LerTopologia(caminho string) (Topologia, error)          // valida: IDs únicos, fontes e atuadores apontam para espaços existentes, capacidades > 0, enums válidos
type LinhaEscala struct { ServicoID string; ViaturaID *string; TipoViatura mensagens.TipoViatura; ComprimentoM float64; EspacoPreferido *string; ChegadaOffset, PartidaOffset time.Duration }
func LerEscalaCSV(caminho string) ([]LinhaEscala, error)        // valida partida > chegada e compatibilidade com o espaço preferido quando receber a topologia (função separada)
func ValidarEscala(t Topologia, linhas []LinhaEscala) error
type Cenario struct { ... }                                     // espelha demo.json
func LerCenario(caminho string) (Cenario, error)
```

## Testes
- Os três ficheiros reais carregam sem erro.
- Topologia com fonte a apontar para espaço inexistente → erro com o ID.
- Escala com `partida <= chegada` → erro com a linha.

## Verificação
```bash
go test ./internal/dadosref/... -v
jq '.espacos | length' dados/topologia_referencia.json    # 54
jq '.fontes | length' dados/topologia_referencia.json     # 54
```

## Não fazer
- Não uses nomes, linhas ou operadores reais do CCTB.
- Não uses YAML (evita uma dependência nova).
