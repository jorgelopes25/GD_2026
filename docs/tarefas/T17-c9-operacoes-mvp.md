# T17 — C9: operações do fluxo vertical (C2, C3, C0)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T16, T05 | C9 | RNF04, RNF06 |

## Objetivo
Implementar as operações que o C2 (estado), o C3 (topologia) e o C0 (projeções, utilizadores, sessões, auditoria) precisam. As operações do C4, C5, C6 são acrescentadas pelas tarefas desses serviços, seguindo o mesmo padrão.

## Ficheiros
```
cmd/c9-acesso-dados/operacoes_estado.go
cmd/c9-acesso-dados/operacoes_topologia.go
cmd/c9-acesso-dados/operacoes_leitura.go
cmd/c9-acesso-dados/operacoes_*_integracao_test.go   (//go:build integracao)
docs/contratos.md                                    secção "Operações do C9"
```
Os tipos de parâmetros e resultados ficam em `internal/acessobd/tipos_<dominio>.go` (os clientes também precisam deles).

## Operações

### Estado (`estado.*`) — esquema `estado_virtual`
| Operação | Parâmetros | Faz | Resultado |
|---|---|---|---|
| `estado.registar_transicao` | `evento` (EventoValidado), `topico`, `particao`, `posicao`, `aplicado` bool, `estado_novo` *EstadoEspaco, `ultimo_evento_id_esperado` *string, `parque` *{`parque_id`, `delta` int} | 1) `INSERT evento_processado` (PK repetida → `ErrDuplicado`); 2) se `aplicado` e `estado_novo`: `UPDATE estado_espaco SET ... WHERE espaco_id=? AND ultimo_evento_id <=> ?` (0 linhas e a linha existe → `ErrConflito`; não existe → `INSERT`); 3) se `parque`: `UPDATE ocupacao_parque SET ocupados = ocupados + ?` (CHECK falha → `ErrConflito`); 4) *upsert* em `sincronizacao_fonte` (`SINCRONIZADO`, `ultimo_evento_em`) | `{}` |
| `estado.obter_espacos` | — | `SELECT` de `estado_espaco` + `sync_status` (o pior das fontes do espaço) | lista de `EstadoEspacoMsg` |
| `estado.obter_parque` | `parque_id` | | `EstadoParqueMsg` ou `ErrNaoEncontrado` |
| `estado.iniciar_parque` | `parque_id`, `capacidade` | *upsert*; mantém `ocupados` se já existir | `EstadoParqueMsg` |
| `estado.obter_posicoes` | `topico` | `SELECT particao, MAX(posicao) FROM evento_processado WHERE topico=? GROUP BY particao` | `map[int32]int64` |
| `estado.atualizar_sincronizacao` | `fonte_id`, `espaco_id`, `sync_status` | *upsert* | `{}` |
| `estado.obter_sincronizacao` | — | todas as linhas | lista |
| `estado.limpar_projecao` | `confirmacao: "APAGAR"` | `DELETE` de `estado_espaco`, `sincronizacao_fonte`, `evento_processado`, e `ocupados=0` | `{apagados: n}`; sem a confirmação exata → `ErrValidacao` |

### Topologia (`topologia.*`) — esquema `topologia`
| Operação | Parâmetros | Faz |
|---|---|---|
| `topologia.listar` | — | devolve `{parque, espacos, fontes, atuadores, vias}` com `versao` |
| `topologia.esta_vazia` | — | `{vazia: bool}` |
| `topologia.gravar_parque` / `gravar_espaco` / `gravar_fonte` / `gravar_atuador` | elemento + `versao_esperada` (0 = criar) | criar: `INSERT` com `versao=1` (existe → `ErrDuplicado`); editar: `UPDATE ... SET versao=versao+1 WHERE id=? AND versao=?` (0 linhas → `ErrConflito`). Devolve o elemento com a nova versão |
| `topologia.remover_elemento` | `tipo`, `id`, `versao_esperada` | `DELETE` (FK violada → `ErrConflito`) |
| `topologia.atribuicoes_ativas_no_espaco` | `espaco_id` | `SELECT COUNT(*) FROM alocacao.atribuicao WHERE espaco_id=? AND estado IN ('PROPOSTA','ATIVA','EM_CURSO')` → `{n}` |

`tipos_viatura` é gravado como JSON.

### Leitura (`leitura.*`) — esquema `leitura`
| Operação | Parâmetros | Faz |
|---|---|---|
| `leitura.aplicar_projecoes` | lista de `{tipo, chave, dados, remover bool}` + `posicoes` (lista `{topico, particao, posicao}`) | *upsert*/`DELETE` em `projecao` e *upsert* em `posicao_topico`, tudo numa transação |
| `leitura.carregar` | `tipos` []string | todas as linhas desses tipos + todas as `posicao_topico` |
| `leitura.obter_utilizador` | `utilizador` | linha (com o hash) ou `ErrNaoEncontrado` |
| `leitura.criar_utilizador` | `utilizador`, `hash`, `papel` | `INSERT` (existe → `ErrDuplicado`) |
| `leitura.contar_utilizadores` | — | `{n}` |
| `leitura.criar_sessao` | `token_hash`, `utilizador`, `expira_em` | `INSERT` |
| `leitura.tocar_sessao` | `token_hash`, `agora`, `nova_expiracao` | devolve a sessão se `terminada=false AND expira_em > agora` e atualiza `ultimo_acesso_em`/`expira_em`; senão `ErrNaoEncontrado` |
| `leitura.terminar_sessao` | `token_hash` | `terminada=true` |
| `leitura.registar_auditoria` | `correlacao_id`, `utilizador`, `comando`, `parametros` | `INSERT` |
| `leitura.concluir_auditoria` | `correlacao_id`, `sucesso`, `erro` | `UPDATE` |

## Testes (integração, contra o MySQL do Compose)
Uma função de teste por operação, incluindo os casos de erro da tabela (`DUPLICADO`, `CONFLITO`, `NAO_ENCONTRADO`). Para `registar_transicao`: o mesmo evento 2× → o segundo `DUPLICADO` e o estado só mudou uma vez; `parque.delta=+1` com `ocupados == capacidade` → `CONFLITO` **e** o `evento_processado` também não ficou gravado (rollback).

## Verificação
```bash
make reset && go test -tags=integracao ./cmd/c9-acesso-dados/... -v
```
