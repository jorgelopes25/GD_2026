# T40 — Alinhar o relatório com a implementação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T01 (decisões aceites), restantes tarefas implementadas | documentação | todos |

## Objetivo
Produzir o texto e as tabelas, prontos a colar no relatório do próximo momento, que tornam o relatório coerente com o que foi implementado. O agente **não edita** o ficheiro Word/PDF; gera um documento de alterações.

## Ficheiros
- `docs/relatorio_alteracoes.md`

## Especificação
O documento tem uma secção por alteração, cada uma com: localização no relatório M2 (secção/tabela/figura), texto atual (resumo), **texto ou tabela novos completos** (em Markdown, prontos a converter), e justificação (decisão Dn ou tarefa Tnn).

Alterações mínimas:
1. **RNF12** (Tabela 11, 4.6, 7.4.8, Tabela 30): nova redação segundo D2.
2. **Tabela 27** (componentes): acrescentar C8 e C9 e os objetos acrescentados (autenticação, adaptador de escalas, avaliação de alertas, temporizadores, pseudonimizador, vigilante de sincronização).
3. **Tabela 28** (tópicos): substituir pela tabela de `docs/contratos.md`.
4. **Tabela 29** (radar): Go 1.27; `golang.org/x/crypto/bcrypt`; papel do C9; ZIG SIM.
5. **Tabela 30** (rastreabilidade): uma linha por RNF com o elemento implementado **e o teste que o prova** (nome do teste da T36, T19, T35, T38).
6. **Secção 4.3** (estrutura das mensagens): referir o envelope e `recebido_em`.
7. **Secção 4.5**: acrescentar o *heartbeat* dos sensores como mecanismo de deteção de fonte indisponível.
8. **Diagramas**: lista exata das caixas e ligações a acrescentar ao diagrama de componentes e ao de implementação (C8, C9, emulador, novos tópicos, `controlo`), para alguém refazer no draw.io.
9. **Correções editoriais**: legendas "Figura X" → numerar (lista com o número proposto para cada figura); tabelas 4, 6 e 8 em falta na numeração (o PDF salta de 3 para 5, de 5 para 7 e de 7 para 9); "Dados de entrada e saída" e "Validação e sincronização" sem número de tabela.
10. **Resultados**: um parágrafo para a secção 7.9 com os números de `docs/desempenho.md` (T37) e o resultado dos testes de integração.

## Verificação
Para cada componente em `cmd/` e cada tópico em `scripts/criar_topicos.sh`, há uma referência em `docs/relatorio_alteracoes.md` (lista de verificação no fim do documento, gerada com `ls cmd/` e o script).
