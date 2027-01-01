# T21 — C3 Topologia: carregamento, validador, comandos e publicação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T05, T07, T17; T22 para os comandos via web (o servidor de comandos usa `internal/gestor`, ver abaixo) | C3 (P3: O2.4.1.c, O2.4.4.c, O2.4.1.d–O2.4.4.d) | RNF06, RNF09 |

## Objetivo
O C3 é o dono da configuração física. Carrega a topologia de referência na primeira execução, valida alterações pedidas pelo Gestor e publica cada elemento no tópico compactado `configuracao`, que os outros serviços seguem sem reiniciar.

## Ficheiros
```
cmd/c3-topologia/main.go
cmd/c3-topologia/validador.go (+ _test)     O2.4.1.c Validador de Topologia
cmd/c3-topologia/comandos.go (+ _test)      tratamento de comandos-gestor topologia.*
cmd/c3-topologia/publicacao.go
```
Se `internal/gestor` (T22) ainda não existir, cria **só** o lado servidor (`internal/gestor/servidor.go`) conforme a especificação da T22, e diz no relatório que o fizeste.

## Especificação

### Arranque
1. `topologia.esta_vazia` → se vazia, lê `FICHEIRO_TOPOLOGIA` (`internal/dadosref`), valida com o validador e grava cada elemento (`gravar_parque`, `gravar_espaco`, …, com `versao_esperada=0`).
2. `topologia.listar` → publica **todos** os elementos em `configuracao` (chave `ChaveConfiguracao(tipo,id)`, `versao` da BD). Republicar a mesma versão é inofensivo.
3. Inicia o servidor de comandos e `MarcarPronto()`.

### Validador (funções puras sobre a topologia completa em memória)
| Regra | Código |
|---|---|
| ID não vazio, ≤ 64 caracteres, `[A-Z0-9-]` | `INVALIDO` |
| Enums válidos; `capacidade > 0`; `comprimento_max_m > 0` quando presente; `tipos_viatura` não vazio para CAIS/LUGAR | `INVALIDO` |
| Fonte e atuador apontam para espaço existente | `INVALIDO` |
| `SENSOR_VAGA` só em CAIS/LUGAR; `CANCELA` só em ACESSO; atuador só em CAIS | `INVALIDO` |
| Remover espaço com fontes/atuadores associados | `CONFLITO` |
| Remover espaço, ou pôr `FECHADO`/`MANUTENCAO`, com atribuições ativas (`topologia.atribuicoes_ativas_no_espaco` > 0) | `CONFLITO` (mensagem diz quantas) |
| Reduzir `capacidade_viaturas` do parque abaixo dos ocupados atuais (`estado.obter_parque`) | `CONFLITO` |

### Comandos (`comandos-gestor`, grupo `c3-topologia`, só `topologia.*`)
| Comando | Parâmetros | Resposta `dados` |
|---|---|---|
| `topologia.listar` | — | topologia completa |
| `topologia.gravar_espaco` | `espaco` + `versao_esperada` | elemento gravado |
| `topologia.gravar_fonte` / `gravar_atuador` / `gravar_parque` | idem | idem |
| `topologia.remover` | `tipo`, `id`, `versao_esperada` | `{}` |
Fluxo: validar → gravar via C9 → publicar em `configuracao` (removido → `removido: true`, mesma chave) → responder. Concorrência: `versao_esperada` desatualizada → `CONFLITO` "a configuração foi alterada por outra pessoa".

## Testes
Validador: uma linha por regra. Comandos: com C9 e produtor falsos, gravar espaço → publica versão 2; remover com atribuição ativa → `CONFLITO` e nada publicado.

## Verificação
```bash
go test ./cmd/c3-topologia/...
make reset && go run ./cmd/c9-acesso-dados & go run ./cmd/c3-topologia &
bash scripts/kafka.sh ler configuracao | wc -l     # ≥ 109 (1 parque + 54 espaços + 54 fontes; + 12 atuadores)
```
Teste RNF09 (depois de T12 e T26): fechar o `CAIS04` com um comando → o C1 e o C4 passam a vê-lo `FECHADO` sem reinício.
No fim, retira o perfil `servicos` do `c3-topologia`.
