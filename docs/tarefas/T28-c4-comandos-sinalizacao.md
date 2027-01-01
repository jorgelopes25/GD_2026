# T28 — C4: comandos de sinalização (padrão outbox)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP+ | M | T27; **só se `docs/decisoes.md` D2 mantiver o C8** | C4 (O2.1.3.d) | RNF03, RNF06, RNF12 |

## Antes de começar
Abre `docs/decisoes.md`, entrada D2. Se estiver `REJEITADA` (sem C8), **para** e reporta que a tarefa não se aplica.

## Objetivo
Quando o estado de um cais muda do ponto de vista da alocação, enviar ao painel de sinalização desse cais o estado a mostrar, sem nunca perder um comando, mesmo se o C4 cair entre gravar e publicar.

## Ficheiros
```
cmd/c4-alocacao/sinalizacao.go (+ _test)
cmd/c9-acesso-dados/operacoes_sinalizacao.go
```
Ativa-se com `SINALIZACAO_ATIVA=true` (omissão `false`).

## Especificação

### Estado desejado de cada painel (função pura)
```go
func EstadoDesejado(ocupado bool, atribuicaoAtiva *Reserva, emConflito bool) (mensagens.EstadoSinalizacao, string /*texto*/)
```
Prioridade: conflito → `ALERTA`; ocupado → `OCUPADO`; atribuição ATIVA no horizonte → `ATRIBUIDO` com o `servico_id`; senão `LIVRE`.
Só se emite comando quando o par (estado, texto) muda para esse atuador.

### Outbox
1. `alocacao.gravar_comando_sinalizacao`: na mesma transação, calcula `versao = MAX(versao)+1` para o atuador, `comando_id = "<atuador_id>-<versao>"`, `INSERT` em `alocacao.comando_sinalizacao` com `estado: PENDENTE`, `validade_s: VALIDADE_COMANDO` (60), `causa_tipo`, `causa_ref`.
2. Publica `ComandoAtuacao` em `comandos-atuacao` (chave `atuador_id`, tópico compactado: só a última versão interessa).
3. `alocacao.marcar_comando_publicado{comando_id}` → `publicado_em = agora`.
4. No arranque e a cada 30 s: `alocacao.listar_comandos_pendentes` (PENDENTE com `publicado_em IS NULL`, ou publicado há mais de `validade_s`) → republica (ou marca `EXPIRADO` se a validade passou e já existe versão mais recente).
5. Consome `confirmacoes-atuacao` (grupo `c4-alocacao-confirmacoes`) → `alocacao.atualizar_comando{comando_id, estado, estado_lido, latencia_ms, confirmado_em}`; ignora confirmações de versões antigas. `FALHADO` com validade por expirar → nova tentativa (`tentativas+1`) até 3.

### Notas da implementação (2026-12-29)
- **Texto do comando:** a tabela não tem coluna `texto`. Para ATRIBUIDO e ALERTA, `causa_ref` é o `atribuicao_id` e o C9 lê o `servico_id` da atribuição (LEFT JOIN); para LIVRE e OCUPADO o texto é vazio.
- **Arranque:** operação extra `alocacao.listar_ultimos_comandos` (última versão de cada atuador). O C4 só conta como já pedido o que está PENDENTE ou CONFIRMADO, para um reinício não reemitir os 12 painéis.
- **Validade passada (ponto 4):** a última versão de um painel já fora da validade **não** é republicada (o C8 responderia EXPIRADO e o painel ficava sem estado). Passa a EXPIRADO (`alocacao.marcar_comando_expirado`) e o estado volta a ser pedido com uma versão nova. Sem C8 a responder, cada painel recebe uma versão nova a cada 60–90 s. Uma versão antiga nunca é republicada.
- **RNF12 no C9:** `gravar_comando_sinalizacao` recusa atuadores que não existem em `topologia.atuador` (NAO_ENCONTRADO) ou que não são SINALIZACAO ativos (INVALIDO).
- **Tentativas:** `max_tentativas` conta o primeiro envio: FALHADO dentro da validade → reenvio, até 3 envios.

## Testes
`EstadoDesejado` (tabela); matar o processo entre 1 e 2 (simulado com uma falha injetada no produtor falso) → no arranque seguinte o comando é republicado; confirmação de versão antiga ignorada.

## Verificação
```bash
go test ./cmd/c4-alocacao/... -run Sinal -v
SINALIZACAO_ATIVA=true ... ; bash scripts/kafka.sh ler comandos-atuacao
```
