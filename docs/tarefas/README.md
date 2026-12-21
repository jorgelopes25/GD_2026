# Tarefas para agentes de IA — Pentágono TwinPark

Um documento por tarefa, escrito para ser entregue a um agente de IA de programação (ex.: Claude Code).

## Como usar

1. O agente lê **sempre** primeiro [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md) (convenções, contratos e regras comuns).
2. Depois lê o documento da tarefa e confirma as dependências em [ESTADO.md](ESTADO.md).
3. Pedido sugerido ao agente:

   > Lê `docs/tarefas/00-CONTEXTO-AGENTE.md` e depois executa a tarefa descrita em `docs/tarefas/T11-c1-rececao.md`. Segue as regras da secção 8 do contexto e termina com o relatório final.

4. Um humano revê o ramo `tarefa/Tnn-...` antes de o juntar a `main`.

Visão geral, marcos e divisão por pessoas: [../TAREFAS_MVP.md](../TAREFAS_MVP.md).

## Lista

| Tarefa | Prioridade | Tamanho | Depende de |
|---|---|---|---|
| [T01 — Preparar as decisões de arquitetura](T01-decisoes-arquitetura.md) | MVP | M | — |
| [T02 — Higiene do repositório, Makefile e CI](T02-higiene-repositorio.md) | MVP | P | — |
| [T03 — Contratos das mensagens (`internal/mensagens`)](T03-contratos-mensagens.md) | MVP | M | T01 (pode avançar com os pressupostos por omissão) |
| [T04 — Biblioteca comum dos serviços](T04-biblioteca-comum.md) | MVP | M | T03 |
| [T05 — Completar os esquemas SQL](T05-esquemas-sql.md) | MVP | M | T01 (pressupostos por omissão chegam) |
| [T06 — Retenção dos tópicos e Compose para os serviços](T06-kafka-compose-servicos.md) | MVP | P | T01, T04 |
| [T07 — Topologia de referência, escala e cenário de demonstração (dados fictícios)](T07-topologia-referencia.md) | MVP | P | T03, T05 |
| [T08 — Simulador de eventos (`cmd/simulador`)](T08-simulador-eventos.md) | MVP | G | T03, T04, T07 |
| [T09 — Simulação do Sistema de Escalas Horárias](T09-stub-escalas.md) | MVP | P | T07, T08 (estrutura do simulador) |
| [T10 — Integração ZIG SIM (GPS)](T10-zigsim-gps.md) | MVP+ | M | T11, T12, T21 |
| [T11 — C1 Aquisição: receção e cadeia de filtros](T11-c1-rececao.md) | MVP | M | T03, T04, T06 |
| [T12 — C1: filtro de validação](T12-c1-validacao.md) | MVP | M | T11; T21 para o inventário real (para testar antes, publica a topologia com o utilitário descrito abaixo) |
| [T13 — C1: deduplicação e ordenação](T13-c1-dedup-ordenacao.md) | MVP | M | T11 (T12 não é obrigatória) |
| [T14 — C1: adaptador de escalas horárias](T14-c1-adaptador-escalas.md) | MVP | P | T09, T11 |
| [T15 — C1: testes da cadeia completa](T15-c1-testes.md) | MVP | P | T11, T12, T13 |
| [T16 — C9 Acesso a Dados: protocolo pedido/resposta sobre Kafka](T16-c9-pedido-resposta.md) | MVP | G | T03, T04, T05, T06 |
| [T17 — C9: operações do fluxo vertical (C2, C3, C0)](T17-c9-operacoes-mvp.md) | MVP | M | T16, T05 |
| [T18 — C2 Estado Virtual: aplicação dos eventos ao estado](T18-c2-aplicacao-eventos.md) | MVP | G | T13, T17 (operações `estado.*`), T21 ou `cmd/publicar-topologia` (T12) |
| [T19 — C2: recuperação e reconstrução do estado](T19-c2-recuperacao.md) | MVP | M | T18, T06 (retenção infinita) |
| [T20 — C2: vigilante de sincronização das fontes](T20-c2-vigilante-sincronizacao.md) | MVP | P | T18, T08 (heartbeat do simulador) |
| [T21 — C3 Topologia: carregamento, validador, comandos e publicação](T21-c3-topologia.md) | MVP | M | T05, T07, T17; T22 para os comandos via web (o servidor de comandos usa `internal/gestor`, ver abaixo) |
| [T22 — C0 Gateway: servidor HTTP, API REST e comandos do Gestor](T22-c0-gateway-api.md) | MVP | M | T03, T04, T16 (`internal/pedidoresposta`) |
| [T23 — C0: autenticação, autorização e sessões](T23-c0-autenticacao.md) | MVP | M | T22, T17 (operações `leitura.*`) |
| [T24 — C0: modelo de leitura (projeções) e difusão em tempo real](T24-c0-projecoes.md) | MVP | M | T18, T17 (`leitura.*`), T22 |
| [T25 — Aplicação web do Gestor (HTML, CSS, JavaScript)](T25-web-gestor.md) | MVP | G | T22, T23, T24 (as páginas de alocações, alertas, previsões e simulação ficam vazias até T27, T32, T30, T35) |
| [T26 — C4 Alocação: motor de atribuição](T26-c4-motor-atribuicao.md) | MVP | G | T14, T18, T21, T17 (padrão das operações) |
| [T27 — C4: conflitos, realocação e libertação](T27-c4-conflitos-realocacao.md) | MVP | G | T26, T22 (`internal/gestor`) |
| [T28 — C4: comandos de sinalização (padrão outbox)](T28-c4-comandos-sinalizacao.md) | MVP+ | M | T27; **só se `docs/decisoes.md` D2 mantiver o C8** |
| [T29 — C8 Atuação e emulador do gateway de sinalização](T29-c8-atuacao-emulador.md) | MVP+ | M | T28; D2 com C8 mantido |
| [T30 — C5 Previsão de lotação (modelo simples)](T30-c5-previsao.md) | MVP | M | T14, T18, T21 |
| [T31 — C6 Gestão de Indicadores: indicadores de utilização](T31-c6-indicadores.md) | MVP | M | T18, T27, T33 (estrutura do serviço) |
| [T32 — C6: regras de alerta e alertas emitidos](T32-c6-regras-alertas.md) | MVP | M | T31, T30, T27, T20, T22 (`internal/gestor`) |
| [T33 — C6: serviço base e registo de anomalias](T33-c6-anomalias.md) | MVP | P | T12, T16, T17 (padrão), T22 (`internal/gestor`) |
| [T34 — Exportação anonimizada e prazo de conservação](T34-c6-exportacao-privacidade.md) | MVP+ | M | T31, T33, T23 |
| [T35 — C7 Simulação isolada e reproduzível](T35-c7-simulacao.md) | MVP+ | G | T26 (`internal/alocacao`), T05, T22 (`internal/gestor`) |
| [T36 — Testes de integração ponta a ponta](T36-testes-integracao.md) | MVP | G | marco M-B (T11–T13, T16–T21, T22–T24); os testes de decisão precisam de T27 e T32 |
| [T37 — Observabilidade e verificação do RNF01 (desempenho)](T37-observabilidade-rnf01.md) | MVP | P | T18, T24, T08 |
| [T38 — Segurança do Kafka: SASL/SCRAM e ACL por componente](T38-seguranca-kafka.md) | Pós | M | MVP concluído (T36 a passar) |
| [T39 — Guião de demonstração e documentação](T39-guiao-demonstracao.md) | MVP | P | T36 (o cenário demo funciona) |
| [T40 — Alinhar o relatório com a implementação](T40-alinhar-relatorio.md) | MVP | M | T01 (decisões aceites), restantes tarefas implementadas |

Caminho crítico: T01 → T03 → T04 → T16 → T12/T13 → T18 → T24 → T25 → T27 → T36.
