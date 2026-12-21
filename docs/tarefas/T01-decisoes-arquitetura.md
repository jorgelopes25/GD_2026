# T01 — Preparar as decisões de arquitetura

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | — | documentação | RNF01, RNF06, RNF08, RNF12 |

## Objetivo
Produzir `docs/decisoes.md`, com uma entrada por divergência entre o relatório M2 (PDF) e o repositório, cada uma com opções, recomendação e consequências. **A decisão é da equipa, não tua.** O teu trabalho é preparar tudo para que a equipa decida numa reunião curta.

## Contexto
O relatório M2 descreve 8 componentes (C0–C7), 8 tópicos, comunicação REST entre o C0 e os serviços, acesso direto de cada serviço ao MySQL e o RNF12 "o sistema não envia comandos a nenhum equipamento". O repositório tem C0–C9, 16 tópicos, o C0 a falar por `comandos-gestor`, só o C9 com acesso à base de dados operacional e uma tabela `topologia.atuador` do tipo `SINALIZACAO` com o tópico `comandos-atuacao`.

## Antes de começar
- Lê `compose.yaml`, `scripts/criar_topicos.sh`, todos os ficheiros em `sql/`, `INFRA.md` e `docs/TAREFAS_MVP.md` (secção 3).
- Se tiveres acesso ao relatório M2 (`M2_GD_CRAFT.docx.pdf`), lê as secções 4.6, 7.5–7.9.

## Ficheiros a criar
- `docs/decisoes.md`

## Passos
1. Cria `docs/decisoes.md` com um cabeçalho que explica o formato e o estado de cada decisão (`PROPOSTA`, `ACEITE`, `REJEITADA`, `SUBSTITUÍDA`).
2. Escreve uma entrada por divergência D1–D8 (lista em `docs/TAREFAS_MVP.md`, secção 3), com este formato exato:

```markdown
## D2 — RNF12 e o componente C8 Atuação
**Estado:** PROPOSTA
**Contexto:** <2–4 frases, com referência à secção do relatório e aos ficheiros do repositório>
**Opções:**
- A) <opção> — prós / contras
- B) <opção> — prós / contras
**Recomendação:** <opção e porquê, em 2–3 frases>
**Consequências:** <ficheiros, tarefas e tabelas do relatório que mudam>
**RNF afetados:** RNF12
**Decidido por / em:** _(preencher pela equipa)_
```

3. Conteúdo mínimo das recomendações (podes melhorar a justificação, não mudes a direção sem explicar porquê):

| Divergência | Recomendação |
|---|---|
| D1 C8/C9 | Manter C8 e C9; acrescentar as linhas às Tabelas 27 e 30 (T40). |
| D2 RNF12 | Reformular: "O sistema não envia comandos a cancelas, barreiras ou sensores. Só pode enviar estados a atuadores de sinalização (`SINALIZACAO`) registados na topologia." Garantido em 3 sítios: ENUM na BD, verificação no C8 (T29), ACL do Kafka (T38). O C8 é MVP+. |
| D3 Tópicos | Adotar os 16 tópicos; `docs/contratos.md` (T03) substitui a Tabela 28. |
| D4 C0 | Escritas por `comandos-gestor`/`respostas-gestor`; leituras de projeções próprias do C0. REST/OpenAPI só entre o browser e o C0. |
| D5 C9 | Manter o C9 como único acesso, **incluindo o C2**, desde que a medição da T16 dê p95 < 50 ms por pedido. Se não der, o C2 ganha credenciais próprias só para o esquema `estado_virtual`. Fica `PROPOSTA` até haver a medição. |
| D6 simulacao-resultados | Aceitar; o C7 publica só resultados, nunca em tópicos de operação (garantido por ACL na T38). |
| D7 Go | Atualizar o radar para Go 1.27. |
| D8 IDs | Usar a numeração do relatório (O2.4.x.d para a topologia); comentários novos já a seguem. |

4. Acrescenta uma secção final "Pressupostos assumidos até à decisão", que diz que até lá todas as tarefas seguem a arquitetura do repositório (secção 3 do contexto).
5. Cria `docs/tarefas/ESTADO.md` se ainda não existir (ver formato abaixo) e marca T01 como `À ESPERA DA EQUIPA`.

Formato de `docs/tarefas/ESTADO.md`:
```markdown
| Tarefa | Estado | Ramo | Atualizado | Notas |
|---|---|---|---|---|
| T01 | À ESPERA DA EQUIPA | tarefa/T01-decisoes | 2026-12-17 | |
```
(uma linha por tarefa T01–T40, estado inicial `POR FAZER`).

## Verificação
- `docs/decisoes.md` tem 8 entradas D1–D8, todas com os 7 campos do formato.
- Cada "Consequências" menciona pelo menos uma tarefa (Tnn).

## Não fazer
- Não marques nenhuma decisão como `ACEITE`.
- Não alteres código, SQL ou Compose nesta tarefa.

## Entrega
Relatório final (contexto, secção 8) e a lista de perguntas que a equipa tem de responder na reunião.
