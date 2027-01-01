# T34 — Exportação anonimizada e prazo de conservação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP+ | M | T31, T33, T23 | C6 (P6.3: O3.3.1.i, O3.3.2.c, O3.3.3.c, O3.3.3.d, O3.3.4.d), C1, C0 | RNF05, RNF08 |

## Objetivo
1. Dados pessoais minimizados: o `viatura_id` em claro **nunca** é guardado nem publicado.
2. Exportar dados em CSV e JSON com auditoria.
3. Apagar os identificadores de viatura depois do prazo de conservação.

## Ficheiros
```
internal/privacidade/pseudonimo.go (+ _test)
cmd/c1-aquisicao/pseudonimizador.go (+ _test)    novo filtro na cadeia
cmd/c6-gestao-indicadores/exportacao.go (+ _test)
cmd/c6-gestao-indicadores/conservacao.go
cmd/c9-acesso-dados/operacoes_exportacao.go
cmd/c0-gateway/api_exportacao.go                 download
```

## Especificação

### Pseudonimização na origem (decisão a registar em `docs/decisoes.md` como PROPOSTA)
O tópico `eventos-validados` tem retenção infinita (event sourcing), por isso apagar dados depois não chega. O C1 substitui `viatura_id` por `HMAC-SHA256(SEGREDO_PSEUDONIMIZACAO, viatura_id)` truncado a 16 caracteres hex, com prefixo `P-`, **antes** de publicar. Novo filtro `Pseudonimizador` entre `Validador` e `Deduplicador`. Também nas escalas (T14). O segredo vem do `.env`; o C1 recusa arrancar se tiver menos de 32 caracteres.
```go
func Pseudonimo(segredo []byte, valor string) string
```

### Exportação (comando `exportacao.criar{tipo, formato, desde, ate}`, máx. 31 dias)
| tipo | Origem (operação C9 `exportacao.consultar_<tipo>`, paginada por 5000) | Colunas |
|---|---|---|
| MOVIMENTOS | `estado_virtual.evento_processado` | `evento_id, fonte_id, espaco_id, viatura_pseudonimo, tipo_evento, estado, ts_evento` |
| INDICADORES | `indicadores.indicador_utilizacao` | `nome, ambito, valor, unidade, periodo_inicio, periodo_fim` |
| ANOMALIAS | `indicadores.anomalia_evento` | `evento_id, fonte_id, espaco_id, origem, motivo, detetado_em` (sem `payload_original`) |
- Escreve `DIR_EXPORTACOES/<exportacao_id>.<csv|json>` (CSV com `encoding/csv`, cabeçalho, UTF-8; JSON como lista).
- `exportacao.registar{...}` grava `exportacao` + `auditoria_exportacao(CRIADA)`.
- Resposta: `{exportacao_id, linhas}`.
- C0: `GET /api/exportacoes/{id}/ficheiro` lê do volume partilhado (só leitura; valida que o `id` é um ULID para evitar *path traversal*), regista `DESCARREGADA` via comando `exportacao.registar_descarga`, `Content-Disposition: attachment`.

### Conservação
Ticker diário (`PERIODO_CONSERVACAO`, 24h): `exportacao.anonimizar_antigos{dias: PRAZO_CONSERVACAO_DIAS (30)}` → `UPDATE ... SET viatura_id = NULL` em `evento_processado` e `escala` mais antigos; apaga ficheiros de exportação com mais de `PRAZO_CONSERVACAO_DIAS`. Regista quantos.

## Testes
`Pseudonimo` determinista e diferente para segredos diferentes; nenhum `V-` em claro em `eventos-validados` depois do filtro; CSV com cabeçalho e número de linhas certo; `id` com `../` → 400.

## Verificação
```bash
go test ./internal/privacidade/... ./cmd/c1-aquisicao/... ./cmd/c6-gestao-indicadores/... ./cmd/c0-gateway/...
bash scripts/kafka.sh ler eventos-validados | grep -c '"V-'      # 0
curl -s -b /tmp/c -H 'X-Requested-With: twinpark' -X POST localhost:8080/api/exportacoes \
  -d '{"tipo":"MOVIMENTOS","formato":"CSV","desde":"...","ate":"..."}'
```
