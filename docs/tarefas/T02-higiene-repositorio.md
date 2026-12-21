# T02 — Higiene do repositório, Makefile e CI

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | — | repositório | RNF09 |

## Objetivo
Deixar o repositório pronto para seis pessoas e vários agentes trabalharem em paralelo: dependências limpas, README útil, comandos padronizados e CI.

## Antes de começar
- `go version` deve dar 1.27.x. `docker compose ps` deve mostrar `kafka`, `mysql-operacional` e `mysql-simulacao`.

## Ficheiros a criar ou alterar
- `go.mod`, `go.sum` (via `go mod tidy`)
- `README.md` (reescrever)
- `.gitignore` (remover a linha `.env` duplicada no fim)
- `INFRA.md` (remover o passo `echo ".env" >> .gitignore`; trocar comandos por alvos do Makefile)
- `Makefile` (novo)
- `.github/workflows/ci.yml` (novo)

## Passos
1. `go mod tidy`. Confirma que `franz-go` e `go-sql-driver/mysql` deixam de ter `// indirect`.
2. `.gitignore`: o ficheiro tem `.env` na secção "# env file" e outra vez no fim. Remove só a do fim.
3. `Makefile` com estes alvos exatos (usa `.PHONY`):

| Alvo | Comando |
|---|---|
| `up` | `docker compose up -d` |
| `up-teste` | `docker compose --profile teste up -d --build` |
| `down` | `docker compose down` |
| `reset` | `docker compose down -v && docker compose up -d` |
| `ps` | `docker compose ps` |
| `verificar` | `go run ./cmd/verificar-infra` |
| `fmt` | `gofmt -w .` |
| `lint` | `test -z "$$(gofmt -l .)" && go vet ./...` |
| `test` | `go test -race ./...` |
| `test-integracao` | `bash scripts/test_integracao.sh` (o script é criado na T36; até lá, o alvo imprime "ainda não existe (T36)" e sai com 0) |
| `run-%` | `go run ./cmd/$*` (ex.: `make run-c1-aquisicao`) |
| `logs-%` | `docker compose logs -f $*` |
| `topicos` | `bash scripts/kafka.sh topicos` |

Acrescenta um alvo `help` por omissão que lista os alvos com uma linha de descrição cada.

4. `.github/workflows/ci.yml`:
   - corre em `push` e `pull_request`;
   - `actions/checkout`, `actions/setup-go` com `go-version-file: go.mod` e cache;
   - passos: `make lint`, `go build ./...`, `go test -race ./...`.
   - Não incluas ainda o *job* de integração (é da T36).
5. `README.md` (em português):
   - 1 parágrafo sobre o projeto (usa a secção 1 do contexto);
   - "Arranque rápido": `cp .env.example .env`, `make up`, `make verificar`;
   - tabela dos componentes (secção 3 do contexto) com a pasta de cada um;
   - ligações para `INFRA.md`, `docs/TAREFAS_MVP.md`, `docs/tarefas/00-CONTEXTO-AGENTE.md`, `docs/decisoes.md`;
   - nota: dados fictícios.
6. `INFRA.md`: atualiza "Primeira vez" para usar `make`. Remove a instrução `go get ...` (o `go mod tidy` já resolve).

## Verificação
```bash
go mod tidy && git diff --exit-code go.mod go.sum   # já arrumado: sem diferenças
make lint
make test
make help
grep -c '^\.env$' .gitignore                         # deve dar 1
```
Se tiveres `act` instalado, corre a CI localmente; se não, explica no relatório que a CI só é validada no primeiro push.

## Não fazer
- Não acrescentes linters externos (golangci-lint, staticcheck) sem autorização.
- Não mudes a versão de Go.
