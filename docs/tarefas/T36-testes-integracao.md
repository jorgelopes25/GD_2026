# T36 — Testes de integração ponta a ponta

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | marco M-B (T11–T13, T16–T21, T22–T24); os testes de decisão precisam de T27 e T32 | todos | RNF02, RNF03, RNF06 |

## Objetivo
Testes automáticos que levantam o sistema completo e provam cada situação da Tabela 4.5 e o cenário de demonstração, de forma estável e repetível, também na CI.

## Ficheiros
```
teste/integracao/main_test.go       TestMain: espera pelos serviços, login no C0
teste/integracao/apoio.go           clientes: C1 (POST /eventos), C0 (API), Kafka (ler tópico), MySQL só leitura
teste/integracao/tabela45_test.go
teste/integracao/recuperacao_test.go
teste/integracao/demo_test.go
scripts/test_integracao.sh
.github/workflows/ci.yml            job "integracao"
```
Todos os ficheiros `_test.go` com `//go:build integracao`.

## Especificação

### `scripts/test_integracao.sh`
```bash
set -euo pipefail
cp -n .env.example .env || true
docker compose --profile servicos --profile teste down -v
docker compose --profile servicos up -d --build      # sem o simulador: os testes enviam os próprios eventos
# espera até todos os serviços estarem healthy (máx. 180 s), senão mostra `docker compose ps` e logs e sai com 1
go test -tags=integracao -count=1 -timeout 15m ./teste/integracao/... "$@"
status=$?
[ "${MANTER:-0}" = 1 ] || docker compose --profile servicos down -v
exit $status
```

### Regras dos testes
- Cada teste usa **IDs próprios** (prefixo único por teste, ex. `T45DUP-`) e espaços diferentes, para os testes não interferirem.
- Esperas com *polling* (`esperarAte(ctx, 20*time.Second, func() bool)`), nunca `time.Sleep` fixo.
- Leem o resultado pela API do C0 (como o Gestor) e, para verificações internas, por SQL **só leitura** com o utilizador root do `.env`.

### Casos (`tabela45_test.go`)
| Teste | Ação | Verificação |
|---|---|---|
| `TestEventoValido` | OCUPACAO no LUG010 | `/api/estado` → LUG010 OCUPADO |
| `TestEventoDuplicado` | o mesmo evento 3× | 1 linha em `evento_processado`; ≥1 anomalia DUPLICADO |
| `TestEventoInvalido` | 4 variantes | estado inalterado; 4 anomalias com os motivos certos |
| `TestSensorDesconhecido` | SENSOR-X | anomalia SENSOR_DESCONHECIDO; nenhum espaço alterado |
| `TestForaDeSequencia` | t=3, t=1 (atrasado > janela) | estado final = o de t=3; anomalia FORA_DE_SEQUENCIA |
| `TestFonteIndisponivel` | com `LIMIARES_SYNC` curto no Compose de teste, parar heartbeats do LUG020 | sync DESATUALIZADO e depois INDISPONIVEL; estado mantido; alerta FONTE_INDISPONIVEL |
| `TestFimReservaComPresenca` | escala curta, ocupar e não libertar | atribuição TERMINADA com motivo FIM_RESERVA_COM_PRESENCA; espaço continua OCUPADO |
| `TestCapacidadeParque` | ENTRADA além da capacidade | anomalia CAPACIDADE_EXCEDIDA; `ocupados == capacidade` |

`recuperacao_test.go`: `TestReinicioC2` (via `docker compose restart c2-estado-virtual` com `os/exec`) e `TestReconstrucao` (compara antes/depois, como na T19).

`demo_test.go`: corre o simulador com `cenarios/demo.json` (perfil `teste`), espera pelo alerta CONFLITO_CAIS, confirma a proposta pela API e verifica S011 no CAIS04 e a decisão gravada com o utilizador.

### CI
Novo *job* `integracao` (depois de `build`), em `ubuntu-latest`, com `make test-integracao`; publica os logs do Compose como artefacto se falhar. Corre só em `push` para `main` e em PR com a etiqueta `integracao` (é lento).

## Verificação
```bash
make test-integracao        # 3 vezes seguidas sem falhas
```
Cola no relatório a duração e o resultado das 3 execuções.
