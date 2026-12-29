# Estado das tarefas

Cada agente atualiza a sua linha ao começar (`EM CURSO`) e ao terminar (`FEITO` ou `BLOQUEADO`).

| Tarefa | Estado | Ramo | Atualizado | Notas |
|---|---|---|---|---|
| T01 | À ESPERA DA EQUIPA | tarefa/T01-decisoes | 2026-12-17 | `docs/decisoes.md` com D1–D8 em PROPOSTA; ver perguntas para a reunião |
| T02 | FEITO | tarefa/T02-higiene | 2026-12-28 | Makefile, CI (gofmt, vet, build, testes -race); junto ao ramo da T23 com go.mod resolvido; C1 e C2 formatados com gofmt para a CI passar |
| T03 | FEITO | tarefa/T03-contratos | 2026-12-28 | `internal/mensagens` em uso por todos os serviços (estado corrigido na revisão de 2026-12-28) |
| T04 | FEITO | tarefa/T04-biblioteca | 2026-12-28 | config, registo, relogio, kafka, servico, metricas em uso (estado corrigido na revisão de 2026-12-28) |
| T05 | FEITO | tarefa/T05-esquemas-sql | 2026-12-28 | `sql/operacional` 01–14 e `sql/simulacao` presentes (trazidos pela T16); o ramo T05 não foi junto (estado corrigido na revisão de 2026-12-28) |
| T06 | FEITO | tarefa/T06-retencao-compose | 2026-12-28 | contido no ramo atual (estado corrigido na revisão de 2026-12-28) |
| T07 | FEITO | tarefa/T07-dados-referencia | 2026-12-28 | `dados/` (topologia, escala, geofence) e `cenarios/demo.json` (estado corrigido na revisão de 2026-12-28) |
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
| T18 | FEITO | tarefa/T18R-c2-ligacao | 2026-12-28 | C2 ligado: topologia de `configuracao`, consumo de `eventos-validados` desde as posições do C9, `estado.registar_transicao` com concorrência otimista (DUPLICADO republica, CONFLITO recarrega e decide outra vez), publicação em `estado` e `anomalias`. Verificado integrado (C9+C3+C1+C2): OCUPACAO/LIBERTACAO chegam ao MySQL e ao tópico `estado`; reinício sem reprocessar. Corrigida também a chave de ordenação vazia em `leitura.contar_utilizadores` (C0) |
| T19 | FEITO | tarefa/T19R-c2-recuperacao | 2026-12-28 | Retoma e reconstrução provadas com testes automáticos (histórico de 400 eventos com duplicados, fora de sequência, parque cheio, espaço desconhecido, mensagem ilegível; paragem em 5 pontos = execução contínua; reconstrução = incremental, sem publicar a jusante; falha passageira do C9 repetida). `scripts/comparar_estado.sh` real. Aceitação ao vivo: cenário demo 4 min com o C2 parado 1 min → sem atraso, 0 duplicados, 52/52 espaços com sensor iguais ao resumo do simulador; reconstrução: 402 eventos relidos em 2,7 s, `diff` vazio, 4 ocupados. Nota: os acessos (ACESSO-N/S) ficam DESCONHECIDO no C2 e LIVRE no resumo, porque as cancelas só mexem no contador do parque |
| T20 | FEITO | tarefa/T20R-c2-vigilante | 2026-12-28 | Vigilante ligado no `main.go`, serializado com o aplicador; `LIMIARES_SYNC` validado no arranque (omissão `SENSOR_VAGA=90s/300s`); fontes da topologia sem registo com prazo desde o arranque; só agrava (SINCRONIZADO volta só com um evento); grava `estado.atualizar_sincronizacao`, publica o espaço com o mesmo estado, `sync_status` = pior das fontes, `FONTE_INDISPONIVEL` uma por episódio (também depois de reiniciar). 8 testes com relógio falso. Integrado (demo 6 min, `SENSOR_VAGA=60s/120s`): LUG007 DESATUALIZADO aos 3m56s e INDISPONIVEL aos 4m56s, 1 anomalia. Corrigido no simulador (T08): `evento_id` passa a incluir o T0, porque a 2.ª corrida era toda DUPLICADO |
| T21 | FEITO | tarefa/T21-c3-topologia | 2026-12-18 | carga inicial, comandos topologia.* com regras de conflito, publicação em configuracao; testes com fakes; verificado ao vivo (criar, editar, versão antiga 409, fechar, remover); RNF09 fica para depois de T26; sem push |
| T22 | FEITO | tarefa/T22-c0-gateway-api | 2026-12-18 | internal/gestor (cliente e servidor, integração a passar), C0 com rotas, SSE, OpenAPI válido (Redocly); projeções provisórias (T24); autenticação em porta até T23; sem push |
| T23 | FEITO | tarefa/T23-c0-autenticacao | 2026-12-28 | login bcrypt (custo 12, hash fixo para utilizador inexistente), limite 5 falhas/15 min por utilizador e IP, sessões no C9 só com SHA-256 do token, cache 10 s, CSRF X-Requested-With, papel GESTOR nas escritas, auditoria antes/depois de cada comando, utilizador inicial, TLS autoassinado; 17 testes (-race); OpenAPI atualizado (cookie tp_sessao); id da auditoria gerado no C0 (não é o correlacao_id do Kafka); sem push |
| T24 | FEITO | tarefa/T24-c0-projecoes | 2026-12-28 | C0 com modelo de leitura dos 7 tópicos (espaços, parque, configuração, atribuições, alertas, previsões, indicadores, simulação), SSE só quando muda, persistência em lote no C9 (leitura.aplicar_projecoes) e arranque a partir do C9 (54 espaços logo após reiniciar); terminadas expiram ao fim de 24 h; corrigidos os nomes dos tipos de projeção no C9 (ESPACO, PARQUE, …); verificado ao vivo com SEM_AUTENTICACAO=1 porque GESTOR_PALAVRA_PASSE não está definido no .env; sem push |
| T25 | FEITO | tarefa/T25-painel-web | 2026-12-28 | Aplicação web sem framework (módulos ES, CSP self): login, mapa (cor + forma/ícone/texto, sem dados, conflito, acessos à parte), alocações com Confirmar/Rejeitar, alertas com reconhecer e aria-live, indicadores com gráfico SVG da previsão, topologia com edição e 409, anomalias filtráveis, simulação preparada para a T35, ecrã do condutor; /api/condutor passa a escolher a atribuição em vigor (EM_CURSO/ATIVA, nunca a REALOCADA nem a PROPOSTA); estáticos com Cache-Control no-cache; verificado no Chrome headless (capturas em docs/capturas), Safari por testar; alocações/alertas verificados com dados injetados no browser (C4 por fazer); sem push |
| T26 | FEITO | tarefa/T26-c4-atribuicao | 2026-12-29 | internal/alocacao (Compativel, Livre, Escolher, puras e deterministas); C4 com memória (configuracao, estado via C9 + tópico, escalas com grupo gravadas no C9, atribuições em vigor), ciclo com ATRIBUICAO e SEM_ESPACO uma vez por serviço, eventos por publicar repetidos; C9 alocacao.gravar_escala, listar_escalas, gravar_atribuicao, atualizar_atribuicao (estado esperado; CONFLITO/NAO_ENCONTRADO), listar_atribuicoes; Margem 3 min em vez de 5 (senão S011 não fica no CAIS03 na demo); verificado ao vivo com o cenário demo (S010 e S011 no CAIS03, reinício sem duplicados); sem push |
| T27 | FEITO | tarefa/T27-c4-conflitos | 2026-12-29 | DetetarConflitos e EscolherRealocacao (cais equivalente ao original primeiro: a demo propõe CAIS04, não CAIS07); acompanhamento (OCUPADO → EM_CURSO/INICIO, LIVRE → TERMINADA/TERMINO, FIM_RESERVA_COM_PRESENCA por prazo; acrescentado: ATIVA sem chegada até ao fim → CANCELADA SEM_CHEGADA); CONFLITO uma vez, PROPOSTA_REALOCACAO, cancelada se o conflito se resolve; comandos alocacao.confirmar_realocacao/rejeitar_realocacao/listar no grupo c4-alocacao-comandos (não c4-alocacao); C9 alocacao.confirmar_realocacao (dois UPDATE na mesma transação); HORIZONTE_CONFLITO (5m); rejeições só em memória; verificado ao vivo com o cenário demo (S010 TERMINADA FIM_RESERVA_COM_PRESENCA, CONFLITO no CAIS03, proposta CAIS04, confirmada pelo C0 → S011 ATIVA no CAIS04 e original REALOCADA, segunda confirmação 409, condutor vê CAIS04); o simulador passou a mandar a viatura, com o preferido ocupado, para um cais equivalente não planeado para outro serviço (a mesma preferência do C4): na demo o S011 físico vai para o CAIS04 (antes ia para o CAIS01 do S029); sem push |
| T28 | POR FAZER | | | |
| T29 | POR FAZER | | | |
| T30 | FEITO | tarefa/T30-c5-previsao | 2026-12-28 | Feita por inteiro (modelo e integração). `Prever` puro com o exemplo à mão (7/12 = 58 %; 12 limitado com risco), limites dos intervalos, chega-e-parte no horizonte, presentes conhecidos; memória de `configuracao`/`estado`/`escalas` relidos desde o início (substitui `alocacao.listar_escalas`, que só existe com o C4); ciclo grava `previsao.gravar` e publica `TIPO:CAIS` (publica mesmo se o registo falhar); `docs/modelo_previsao.md`. Presentes (`alocacoes` EM_CURSO) por ligar até haver C4. Integrado: previsão igual ao cálculo à mão nos 3 horizontes, 16 linhas no registo. Corrigido no C1 (T14): `/escalas` lia uma lista em vez do objeto `{gerado_em, servicos}` do contrato (nunca publicou uma escala) e o hash usava endereços de ponteiros (republicava tudo a cada consulta) |
| T31 | POR FAZER | | | |
| T32 | POR FAZER | | | |
| T33 | FEITO | tarefa/T33-c6-anomalias | 2026-12-28 | Serviço C6 com partes independentes (anomalias, comandos; uma que falhe termina o serviço). Consumidor de `anomalias` no grupo `c6-anomalias` → `indicadores.gravar_anomalia` (DUPLICADO ignorado, motivo `<MOTIVO>: <detalhe>` ≤ 255 caracteres); comando `indicadores.listar_anomalias` (fonte_id, motivo, desde/ate inclusivos, limite ≤ 500, omissão 100). C9: operações com consulta fixa (filtros ausentes = NULL). C0: `/api/anomalias` passa a enviar os filtros com os nomes e tipos certos e recusa os mal escritos com 400 (antes ia `fonte` e `limite` em texto). Testes: 15 unitários no C6, integração no C9 contra MySQL (reentrega, filtros). Integrado: 328 anomalias do histórico registadas, sensor desconhecido visível em `/api/anomalias`, reinício sem reler |
| T34 | POR FAZER | | | |
| T35 | POR FAZER | | | |
| T36 | POR FAZER | | | |
| T37 | POR FAZER | | | |
| T38 | POR FAZER | | | |
| T39 | POR FAZER | | | |
| T40 | POR FAZER | | | |

## Plano até à apresentação (revisto a 2026-12-28)

Meta: dois cenários funcionais.
- **Cenário A, físico ↔ virtual.** Um telemóvel com ZIG SIM faz de autocarro. Ao atravessar a geofence, o C1 gera uma ENTRADA e o gémeo atualiza a ocupação no mapa. Com o ZIG SIM desligado, o GPS-01 passa a DESATUALIZADO e depois a INDISPONIVEL. No sentido inverso, o C4 decide e o C8 envia o comando ao painel de sinalização emulado. **Pressupõe que a D2 mantém o C8 (confirmar na reunião da T01).**
- **Cenário B, conflito no CAIS03.** Os 8 passos da secção 10 do contexto, com o simulador e `cenarios/demo.json`.

Ordem de execução. Dentro de cada fase, as tarefas na mesma linha podem correr em paralelo.

| Fase | Tarefas | Depende de | Resultado |
|---|---|---|---|
| 0 | ~~Corrigir este ficheiro, juntar a T02~~ (feito) | — | — |
| 1 | **T18** (reaberta) · T33 · T30 (lógica pura) | T17, T21; T33 já desbloqueada | o gémeo aplica eventos e publica `estado` |
| 1 | T19 (reaberta) · T20 (reaberta) · T24 | T18 | recuperação, sincronização, projeções e SSE no C0 |
| 2 | T25 (login, mapa, alertas, alocações, anomalias primeiro) | T24 | **Marco 1a: cenário A, físico → virtual** |
| 3 | T26 → T27 | T18, T14, T21 | atribuição de cais, conflito, realocação |
| 3 | T28 → T29 | T27, D2 | **Marco 1b: cenário A completo (virtual → físico)** |
| 3 | T30 (integração) · T31 → T32 | T30: T14, T18, T21; T31: T18, T27, T33; T32: T31, T30, T27, T20 | previsão, indicadores, alertas → **Marco 2: cenário B** |
| 4 | T36 → T37 · T39 | marcos 1b e 2 | testes ponta a ponta, números do RNF01, guião e vídeo de reserva |
| Depois | T34, T35, T38 · T40 (em paralelo, quando a T01 estiver aceite) | — | — |

Caminho crítico: T18 → T26 → T27 → T31 → T32 → T36 → T39. As tarefas T28 → T29 e T24 → T25 correm ao lado.
