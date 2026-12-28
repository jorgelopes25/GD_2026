# Estado das tarefas

Cada agente atualiza a sua linha ao começar (`EM CURSO`) e ao terminar (`FEITO` ou `BLOQUEADO`).

| Tarefa | Estado | Ramo | Atualizado | Notas |
|---|---|---|---|---|
| T01 | À ESPERA DA EQUIPA | tarefa/T01-decisoes | 2026-12-17 | `docs/decisoes.md` com D1–D8 em PROPOSTA; ver perguntas para a reunião |
| T02 | POR FAZER | | | |
| T03 | POR FAZER | | | |
| T04 | POR FAZER | | | |
| T05 | POR FAZER | | | |
| T06 | POR FAZER | | | |
| T07 | POR FAZER | | | |
| T08 | FEITO | tarefa/T08-simulador-eventos | 2026-12-18 | `cmd/simulador` com 33 testes a passar; `--duracao` acrescentado (decisão PROPOSTA); sem push |
| T09 | FEITO | tarefa/T09-stub-escalas | 2026-12-18 | GET /escalas(.csv), POST /controlo/escalas, `escalas_indisponivel`; secção 6 de contratos.md; sem push |
| T10 | FEITO | tarefa/T10-zigsim-gps | 2026-12-21 | parser no formato real, GPS-01 (uuid 1234), geofence e histerese; verificado ao vivo (SAIDA e ENTRADA em eventos-validados); falta a equipa confirmar o polígono em dados/geofence.json |
| T11 | FEITO | tarefa/T11-c1-rececao | 2026-12-18 | receção HTTP/UDP, cadeia com passagens; testes com -race; C1 no Compose; sem push |
| T12 | FEITO | tarefa/T12-c1-validacao | 2026-12-18 | nove regras em Validar(), inventário com versões, publicar-topologia para desenvolvimento; T21 ainda por fazer; sem push |
| T13 | FEITO | tarefa/T13-c1-dedup-ordenacao | 2026-12-21 | deduplicador com TTL/máximo, ordenador com janela de 2s, 7 testes a passar com race; sem push |
| T14 | FEITO | tarefa/T14-c1-adaptador-escalas | 2026-12-22 | consultor periódico de escalas, publica alterações (hash), 6 testes; exceção autorizada RNF12; sem push |
| T15 | FEITO | tarefa/T15-c1-testes | 2026-12-22 | Tabela 4.5 (8 casos), reordenação, cadeia real com relogio.Falso; topologia de referência carregada; testdata/tabela45/; sem push |
| T16 | FEITO | tarefa/T16-c9-pedido-resposta | 2026-12-18 | C9 + pedidoresposta + acessobd; integração a passar; 2 réplicas p50 22,7 ms, p95 44,7 ms, p99 52,1 ms (2000 pedidos); sql/ de T05 trazido de 5dfdd1b; sem push |
| T17 | FEITO | tarefa/T17-c9-operacoes | 2026-12-18 | 24 operações (estado, topologia, leitura) com testes de integração a passar; limpar_projecao testado só na recusa; secção 7 de contratos.md; sem push |
| T18 | FEITO | tarefa/T18-c2-aplicacao-eventos | 2026-12-22 | Máquina de estados completa (transicoes, aplicador, topologia, 10 testes); estrutura de Kafka/C9 pronta; sem push |
| T19 | FEITO | tarefa/T19-c2-recuperacao | 2026-12-22 | Modo reconstrução com flag RECONSTRUIR, teste de retoma, script comparar_estado.sh; integração C9 requer detalhe; sem push |
| T20 | FEITO | tarefa/T20-c2-vigilante-sincronizacao | 2026-12-22 | Vigilante de sincronização, Classificar() com 6 testes, ciclo periódico, configuração LIMIARES_SYNC/PERIODO_VIGILANCIA, publicação de anomalias; métodos na topologia para gerenciar fontes; sem push |
| T21 | FEITO | tarefa/T21-c3-topologia | 2026-12-18 | carga inicial, comandos topologia.* com regras de conflito, publicação em configuracao; testes com fakes; verificado ao vivo (criar, editar, versão antiga 409, fechar, remover); RNF09 fica para depois de T26; sem push |
| T22 | FEITO | tarefa/T22-c0-gateway-api | 2026-12-18 | internal/gestor (cliente e servidor, integração a passar), C0 com rotas, SSE, OpenAPI válido (Redocly); projeções provisórias (T24); autenticação em porta até T23; sem push |
| T23 | FEITO | tarefa/T23-c0-autenticacao | 2026-12-28 | login bcrypt (custo 12, hash fixo para utilizador inexistente), limite 5 falhas/15 min por utilizador e IP, sessões no C9 só com SHA-256 do token, cache 10 s, CSRF X-Requested-With, papel GESTOR nas escritas, auditoria antes/depois de cada comando, utilizador inicial, TLS autoassinado; 17 testes (-race); OpenAPI atualizado (cookie tp_sessao); id da auditoria gerado no C0 (não é o correlacao_id do Kafka); sem push |
| T24 | POR FAZER | | | |
| T25 | POR FAZER | | | |
| T26 | POR FAZER | | | |
| T27 | POR FAZER | | | |
| T28 | POR FAZER | | | |
| T29 | POR FAZER | | | |
| T30 | POR FAZER | | | |
| T31 | POR FAZER | | | |
| T32 | POR FAZER | | | |
| T33 | POR FAZER | | | |
| T34 | POR FAZER | | | |
| T35 | POR FAZER | | | |
| T36 | POR FAZER | | | |
| T37 | POR FAZER | | | |
| T38 | POR FAZER | | | |
| T39 | POR FAZER | | | |
| T40 | POR FAZER | | | |
