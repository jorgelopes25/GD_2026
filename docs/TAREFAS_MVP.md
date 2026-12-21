# Pentágono TwinPark — Tarefas para o protótipo MVP

Documento de trabalho da Equipa 4. Parte do relatório do Momento 2 (CRAFT) e do estado do repositório a 17/12/2026 (commit `9b0108f`).

Instruções detalhadas para agentes de IA, uma por tarefa: [docs/tarefas/](tarefas/README.md).

Tamanho de cada tarefa: **P** ≈ 1 dia · **M** ≈ 2–3 dias · **G** ≈ 4–5 dias (uma pessoa).
Prioridade: **MVP** = obrigatório para a demonstração · **MVP+** = desejável, corta-se se faltar tempo · **Pós** = depois do MVP.

---

## 1. Ponto de situação

### O que já existe
| Área | Estado |
|---|---|
| Infraestrutura Docker | Kafka 4.3.1 (KRaft, 1 nó), `mysql-operacional` e `mysql-simulacao` arrancam e ficam *healthy*. Verificado com `go run ./cmd/verificar-infra`. |
| Tópicos Kafka | 16 tópicos criados com 2 partições; `configuracao` e `comandos-atuacao` são compactados. |
| Esquemas MySQL | 6 esquemas operacionais (10 tabelas) e 1 de simulação (2 tabelas); utilizadores `c9` e `c7` com permissões limitadas. |
| Estrutura Go | Pastas `cmd/` para C0–C9, `simulador` e `emulador-gateway`, **todas vazias** (só `.gitkeep`). `internal/mensagens/` vazia. `web/` vazia. |
| Dockerfile | Imagem genérica para qualquer serviço (`--build-arg SERVICO=...`). |

### O que falta (resumo)
1. **Nenhum serviço está implementado.** Não existe ainda nenhum fluxo de dados entre o mundo físico (simulado) e o gémeo.
2. **Os contratos das mensagens não existem** (`internal/mensagens` vazia), e são eles que todos os serviços partilham.
3. **Faltam tabelas essenciais**: registo de atribuições e realocações (O2.1.2.d), escalas horárias, capacidade e restrições dos cais, regras de alerta, alertas emitidos, indicadores, utilizadores e sessões.
4. **A retenção do tópico `eventos-validados` é a predefinida do Kafka (7 dias).** Como este tópico é a origem do estado (event sourcing, Tabela 26), os eventos com mais de 7 dias perdem-se e deixa de ser possível reconstruir o estado. Tem de ficar com `retention.ms=-1`.
5. **`go.mod` tem todas as dependências marcadas `// indirect`**, sinal de que nunca se correu `go mod tidy` depois de haver código que as usa.
6. **Não há testes, CI, README nem guião de demonstração.**
7. **O repositório e o relatório M2 não descrevem a mesma arquitetura** (secção 3). É preciso decidir qual vale antes de programar.

---

## 2. Definição do MVP

### Objetivo
Demonstrar, ponta a ponta e com dados simulados, o ciclo de um gémeo digital: **evento físico → validação → estado virtual → informação → conhecimento → apoio à decisão**, numa aplicação web autenticada para o Gestor.

### Cenário de demonstração (critério de aceitação global)
É o exemplo DIKW da secção 5.5 do relatório:

1. O simulador arranca com a topologia de referência e uma escala horária.
2. O mapa do Gestor mostra, em tempo real, cais e lugares a passar entre livre e ocupado.
3. Um autocarro fica no **CAIS03** para além do fim previsto e há uma chegada programada para esse cais daqui a 10 minutos.
4. O sistema deteta o conflito, emite um **alerta** e propõe um **cais alternativo compatível**.
5. O Gestor confirma a realocação na interface; a decisão fica registada (nível Sabedoria).
6. Pelo caminho, o simulador injeta eventos duplicados, fora de ordem, inválidos e de um sensor desconhecido. Nenhum deles altera o estado indevidamente e todos aparecem como anomalias.
7. Um sensor deixa de comunicar. O espaço aparece como **desatualizado** com o último estado válido.
8. Para-se o contentor do C2 a meio, volta a arrancar e o estado é recuperado sem intervenção.

### Dentro do MVP
C0 (gateway + web + autenticação), C1, C2, C3, C9, simulador, C4 (atribuição + conflito + realocação), C5 (previsão simples), C6 (indicadores + alertas).

### Fora do MVP (MVP+ ou Pós)
C7 Simulação completa, C8 Atuação e emulador do gateway de sinalização, exportação anonimizada, integração ZIG SIM/GPS, segurança SASL/ACL no Kafka, HTTPS com certificado válido.

---

## 3. Divergências entre o relatório M2 e o repositório

O repositório já segue uma versão da arquitetura **posterior** à do PDF do M2 (refere Anexos A.3–A.8 e Tabela A7, que o PDF não tem). Estas diferenças têm de ser fechadas na tarefa **T01**:

| # | Relatório M2 (PDF) | Repositório | Impacto |
|---|---|---|---|
| D1 | 8 componentes (C0–C7) | 10 componentes (C0–C9) + emulador do gateway | C8 e C9 não têm objetos 4SRS, nem linhas nas Tabelas 27 e 30 |
| D2 | **RNF12: o sistema não envia comandos a nenhum equipamento** | Tabela `topologia.atuador` (SINALIZACAO), tópico `comandos-atuacao`, C8 Atuação | Contradição direta com o RNF12 do M1. É preciso reformular o RNF12 (ex.: «só sinalização, nunca cancelas») ou retirar o C8 |
| D3 | Tabela 28: 8 tópicos | 16 tópicos (`comandos-gestor`, `respostas-gestor`, `pedidos-bd`, `respostas-bd`, `indicadores`, `simulacao-resultados`, `comandos-atuacao`, `confirmacoes-atuacao`) | A Tabela 28 tem de ser atualizada |
| D4 | O Gestor fala com os serviços por REST através do C0 | C0 usa os tópicos `comandos-gestor` e `respostas-gestor` | Muda o desenho do C0 e o diagrama de implementação |
| D5 | Cada serviço liga-se ao MySQL («SQL entre os serviços e as bases de dados») | Só o C9 tem credenciais na instância operacional; os outros pedem por `pedidos-bd`/`respostas-bd` | Acrescenta um salto Kafka a cada leitura/escrita: risco para o RNF01 (ver T16) |
| D6 | C7 não publica em nenhum tópico | Existe `simulacao-resultados` | Confirmar que o C7 só publica resultados, nunca estado |
| D7 | Go 1.26 | `go 1.27.4` e `golang:1.27-alpine` | Atualizar o radar (Tabela 29) |
| D8 | Topologia: objetos O2.4.x | Comentários SQL usam O2.3.x; `alocacao` refere O2.1.3.d | Alinhar a numeração dos objetos |

---

## 4. Ordem de trabalho e marcos

| Marco | Tarefas | Resultado demonstrável |
|---|---|---|
| **M-A Fundações** (semanas 1–2) | T01–T07, T16 | Decisões fechadas, contratos e biblioteca comum, esquemas completos, topologia de referência carregada |
| **M-B Fluxo vertical** (semanas 3–4) | T08–T09, T11–T13, T15, T17–T22, T24–T25 | Simulador → C1 → C2 → mapa em tempo real no browser, com anomalias e fontes desatualizadas |
| **M-C Decisão** (semanas 5–6) | T23, T26–T27, T30–T33, T36–T37 | Cenário de demonstração completo (secção 2), com login |
| **M-D Extensões** (semanas 7–8) | T10, T14, T28–T29, T34–T35, T38–T40 | Simulação, sinalização, exportação, segurança Kafka, relatório M3 |

Caminho crítico: **T01 → T03 → T04 → T16 → T12/T13 → T18 → T24 → T25 → T27 → T36**.

---

## 5. Tarefas

### E0 — Fundações

#### T01 · Fechar as decisões de arquitetura · MVP · M
**Depende de:** —
**Porquê:** as divergências D1–D8 mudam o código de quase todos os serviços.
**Fazer:**
- Decidir, para cada linha da tabela da secção 3, se vale o relatório ou o repositório.
- D2 (RNF12) é a mais importante: se o C8 se mantiver, reescrever o RNF12 de forma verificável (ex.: «o sistema só envia comandos a atuadores do tipo SINALIZACAO registados na topologia; nunca a cancelas ou barreiras») e garantir isso na base de dados (`ENUM('SINALIZACAO')`) e no C8 (T29).
- D5: decidir se o C2 (caminho mais quente) também passa pelo C9, ou se tem exceção com escrita direta. Basear a decisão na medição pedida em T16.
- Registar cada decisão em `docs/decisoes.md` (contexto, decisão, consequências, RNF afetados).

**Feito quando:** `docs/decisoes.md` existe com uma decisão por divergência, aprovada pela equipa; a lista de componentes e tópicos é final.

#### T02 · Higiene do repositório · MVP · P
**Depende de:** —
**Fazer:**
- `go mod tidy` (as dependências deixam de estar `// indirect`).
- `README.md` com o objetivo, o arranque em 3 comandos e uma ligação para `INFRA.md` e este documento.
- Remover o `.env` duplicado no `.gitignore` (aparece duas vezes) e o passo `echo ".env" >> .gitignore` do `INFRA.md`, que o duplica outra vez.
- `Makefile` com `up`, `down`, `reset` (`down -v` + `up`), `verificar`, `test`, `test-integracao`, `lint`, `run-<serviço>`.
- CI no GitHub Actions: `go build ./...`, `go vet ./...`, `go test ./...` em cada push e PR.

**Feito quando:** a CI passa em `main` e uma pessoa nova põe a infraestrutura a correr só a partir do README.

#### T03 · Contratos das mensagens (`internal/mensagens`) · MVP · M
**Depende de:** T01
**Fazer:**
- Um envelope comum: `mensagem_id`, `tipo`, `versao_esquema`, `origem` (componente), `correlacao_id`, `criado_em` (UTC, RFC 3339 com ms) e `payload`.
- Uma struct Go por tópico, com etiquetas JSON em `snake_case` iguais às da Tabela 5 (`evento_id`, `fonte_id`, `espaco_id`, `viatura_id`, `tipo_evento`, `estado`, `timestamp`), mais `recebido_em` atribuído pelo C1.
- Enums como tipos Go com validação: `TipoEvento` (ENTRADA, SAIDA, OCUPACAO, LIBERTACAO), `EstadoEspaco` (OCUPADO, LIVRE, DESCONHECIDO), `SyncStatus`, estados de atribuição, severidade de alerta.
- Definir e documentar a **chave de partição** de cada tópico. Proposta:

| Tópico | Chave | Razão |
|---|---|---|
| eventos-validados, estado, alocacoes | `espaco_id` | ordem por espaço (RNF02) |
| anomalias | `fonte_id` | |
| escalas | `servico_id` | |
| configuracao (compactado) | `id` do elemento | guarda a última versão de cada elemento |
| comandos-atuacao (compactado), confirmacoes-atuacao | `atuador_id` | |
| comandos-gestor, respostas-gestor | `correlacao_id` | |
| pedidos-bd, respostas-bd | ver T16 | |
| previsoes, indicadores, alertas, simulacao-resultados | id do horizonte / indicador / alerta / cenário | |

- Exemplos JSON válidos e inválidos em `internal/mensagens/testdata/`, usados nos testes.
- `docs/contratos.md` com a tabela de tópicos (publica, subscreve, chave, esquema), que substitui a Tabela 28.

**Feito quando:** `go test ./internal/mensagens` serializa e valida todos os exemplos; cada tópico tem struct, chave e exemplo.

#### T04 · Biblioteca comum dos serviços (`internal/`) · MVP · M
**Depende de:** T03
**Fazer:**
- `internal/kafka`: produtor idempotente (franz-go), consumidor em grupo com **commit manual depois de processar** (entrega pelo menos uma vez; a idempotência fica nos consumidores), serialização com o envelope.
- `internal/config`: leitura de variáveis de ambiente com valores por omissão (reaproveitar `carregarEnv` do `verificar-infra`).
- `internal/registo`: `log/slog` em JSON com `servico`, `correlacao_id` e `evento_id`.
- `internal/servico`: arranque e paragem limpa (SIGTERM), endpoint `/saude` para o healthcheck do Compose.
- `internal/relogio`: interface de relógio, para testar temporizadores sem esperar.

**Feito quando:** um serviço de exemplo publica e consome uma mensagem com 30 linhas de código próprio; existem testes unitários da serialização.

#### T05 · Completar os esquemas SQL · MVP · M
**Depende de:** T01
**Fazer:**
- `topologia.espaco`: acrescentar `capacidade`, `comprimento_max_m`, `tipos_viatura` (ou tabela `restricao`), `zona`, `estado_operacional` (ATIVO, MANUTENCAO, FECHADO).
- `topologia.via` para a rede de circulação (O2.4.3.d). Só a estrutura; MVP+ no uso.
- `alocacao.escala`: `servico_id`, `viatura_id`, `tipo_viatura`, `comprimento_m`, `chegada_prevista`, `partida_prevista`, `recebida_em`.
- `alocacao.atribuicao` (O2.1.2.d, nível Sabedoria): `atribuicao_id`, `servico_id`, `espaco_id`, `inicio_previsto`, `fim_previsto`, `estado` (PROPOSTA, ATIVA, TERMINADA, REALOCADA, CANCELADA), `motivo`, `substitui_id`, `decidido_por`, `decidido_em`.
- `indicadores.indicador_utilizacao`, `indicadores.regra_alerta` (com `versao`), `indicadores.alerta_emitido`, `indicadores.exportacao` e `indicadores.auditoria_exportacao`.
- `leitura`: projeções de alocações, alertas, previsões e indicadores; `utilizador` (hash bcrypt, papel) e `sessao` (expiração).
- `simulacao.cenario_referencia` e `versao` do cenário.
- Alinhar a numeração dos objetos nos comentários (D8).
- Os scripts só correm quando o volume é criado. Numerar os ficheiros novos e documentar que é preciso `make reset`, ou adotar uma ferramenta de migrações (ex.: `golang-migrate`).

**Feito quando:** `make reset && make verificar` mostra todas as tabelas; cada tabela tem o componente dono e o objeto 4SRS em comentário.

#### T06 · Kafka e Compose para os serviços · MVP · P
**Depende de:** T01, T04
**Fazer:**
- `criar_topicos.sh`: `eventos-validados` com `retention.ms=-1` (é o registo de eventos do event sourcing). Rever também a retenção de `escalas`, `alocacoes` e `anomalias`.
- Uma entrada em `compose.yaml` por serviço: `build` com `SERVICO`, variáveis de ambiente, `depends_on` (kafka-init concluído, MySQL *healthy*), healthcheck em `/saude` e `restart: unless-stopped`.
- Portas: C0 em `8080` (HTTP/HTTPS); C1 em `8081/tcp` (HTTP) e `9000/udp` (ZIG SIM).
- Simulador e emuladores num perfil próprio: `docker compose --profile teste up`.
- C9 com `deploy.replicas: 2`, sem `container_name` nem porta fixa.

**Feito quando:** `docker compose --profile teste up -d` arranca tudo e `docker compose ps` mostra todos os serviços *healthy*.

#### T07 · Topologia de referência (dados fictícios) · MVP · P
**Depende de:** T05
**Fazer:**
- `dados/topologia_referencia.json` com um terminal fictício inspirado no CCTB, por exemplo 12 cais (com comprimento e tipos de viatura), 40 lugares, 2 acessos com cancela, um sensor por espaço e um atuador de sinalização por cais (se o C8 ficar).
- `dados/escala_exemplo.csv` com um dia de chegadas e partidas, que inclua o conflito do cenário de demonstração.
- Deixar claro no ficheiro que os dados são fictícios.

**Feito quando:** o C3 (T21) carrega o ficheiro sem erros e o simulador (T08) usa os mesmos identificadores.

---

### E1 — Dados de teste

#### T08 · Simulador de eventos (`cmd/simulador`) · MVP · G
**Depende de:** T03, T07
**Fazer:**
- Gerar eventos de vaga (OCUPACAO, LIBERTACAO) e de cancela (ENTRADA, SAIDA) a partir da escala, com permanências aleatórias e uma semente fixa (`--semente`): a mesma semente dá a mesma sequência.
- Acelerar o tempo (`--velocidade 60` = 1 hora por minuto).
- Enviar para o C1 por HTTP (`POST /eventos`) e por UDP.
- Injeção de falhas configurável, uma por cada linha da Tabela 4.5: `--duplicados 5%`, `--fora-de-ordem 5%`, `--invalidos 2%`, `--sensor-desconhecido`, `--falha-fonte SENSOR07@10m`, `--atraso-partida CAIS03@+15m`.
- Cenários em ficheiro (`cenarios/demo.json`), incluindo o da secção 2.

**Feito quando:** `simulador --cenario cenarios/demo.json --semente 42` reproduz sempre a mesma sequência de eventos e o conflito no CAIS03.

#### T09 · Simulação do Sistema de Escalas Horárias · MVP · P
**Depende de:** T07
**Fazer:** um endpoint `GET /escalas?desde=...` (dentro do simulador) que serve a escala do CSV em JSON, e que pode simular indisponibilidade para testar o RNF03.
**Feito quando:** o adaptador do C1 (T14) recebe a escala e deteta a indisponibilidade.

#### T10 · Integração ZIG SIM (GPS) · MVP+ · M
**Depende de:** T11
**Fazer:** configurar a app ZIG SIM para enviar JSON por UDP para o C1; documentar o formato recebido; associar o UUID do telemóvel a um `fonte_id` do inventário; converter a posição num evento ENTRADA/SAIDA por *geofence* do terminal.
**Feito quando:** entrar e sair de uma área definida com o telemóvel gera ENTRADA/SAIDA visíveis no mapa.

---

### E2 — C1 Aquisição (pipes and filters)

#### T11 · Receção · MVP · M
**Depende de:** T04
**Fazer:**
- Servidor HTTP (`POST /eventos`, um evento ou uma lista) e servidor UDP.
- Limite de tamanho por mensagem; atribuição de `recebido_em`.
- O C1 **só recebe**: não há nenhum cliente de saída para dispositivos (RNF12, verificável por revisão do código).
- Cadeia de filtros explícita: `receber → validar → deduplicar → ordenar → publicar`, cada etapa como função testável.

**Feito quando:** um evento enviado por `curl` aparece em `eventos-validados` (`bash scripts/kafka.sh ler eventos-validados`).

#### T12 · Filtro de validação · MVP · M
**Depende de:** T11, T21 (inventário publicado em `configuracao`)
**Fazer:**
- Campos obrigatórios, enums válidos e `timestamp` não futuro (com tolerância configurável).
- Fonte conhecida e ativa, e espaço coerente com a fonte. O inventário vem do tópico compactado `configuracao`, mantido em memória.
- Rejeitados → tópico `anomalias`, com o `payload` original e o `motivo` (evento inválido, sensor desconhecido).

**Feito quando:** os testes cobrem as situações «evento inválido» e «sensor desconhecido» da Tabela 4.5, e nenhum evento rejeitado chega a `eventos-validados`.

#### T13 · Deduplicação e ordenação · MVP · M
**Depende de:** T11
**Fazer:**
- Deduplicação por `evento_id` numa cache com TTL. A garantia final é a chave primária em `estado_virtual.evento_processado` (C2).
- *Buffer* de reordenação por `espaco_id`, com uma janela curta configurável (ex.: 2 s).
- Um evento que chega depois da janela e é mais antigo do que o último publicado vai para `anomalias` com o motivo «fora de sequência» («avaliar a consistência temporal»).
- Publicar com a chave `espaco_id`.

**Feito quando:** com `--duplicados 5% --fora-de-ordem 5%`, a sequência por espaço em `eventos-validados` está ordenada e sem repetições.

#### T14 · Adaptador de escalas · MVP · P
**Depende de:** T09
**Fazer:** consulta periódica ao sistema de escalas, normalização e publicação em `escalas`. Se a fonte falhar, mantém a última escala e publica uma anomalia de fonte indisponível.
**Feito quando:** desligar o endpoint de escalas não para o C1, e o alerta correspondente aparece no C6.

#### T15 · Testes do C1 · MVP · P
**Depende de:** T12, T13
**Fazer:** testes de tabela para cada filtro, um caso por cada linha da Tabela 4.5, mais um teste da cadeia completa sem Kafka.
**Feito quando:** `go test ./cmd/c1-aquisicao/...` tem pelo menos 80% de cobertura dos filtros.

---

### E3 — C9 Acesso a Dados

#### T16 · Protocolo pedido/resposta sobre Kafka · MVP · G
**Depende de:** T03, T04
**Fazer:**
- **Operações com nome** (ex.: `aplicar_evento`, `obter_estado_espacos`, `registar_atribuicao`) numa lista fechada. **Nunca SQL vindo da mensagem.**
- Cada operação corre numa transação (RNF06) e é idempotente pelo `pedido_id`.
- Correlação das respostas: `respostas-bd` com a chave `origem`, e cada serviço lê só as respostas que lhe pertencem. Atenção: com 2 réplicas do serviço que pede, a resposta tem de chegar à réplica certa (ex.: chave `origem+instancia`, ou consumidor sem grupo que filtra por `correlacao_id`).
- Biblioteca cliente `internal/acessobd` com *timeout* e erros tipificados.
- **Medir a latência de ida e volta** (p50, p95) com 2 réplicas e levar o valor a T01/D5.

**Feito quando:** um teste de integração faz 1000 pedidos concorrentes sem respostas perdidas ou trocadas, e a latência está registada em `docs/decisoes.md`.

#### T17 · Operações do MVP no C9 · MVP · M (incremental)
**Depende de:** T16, T05
**Fazer:** implementar as operações à medida que cada serviço precisa delas: C2 (aplicar evento + estado + sincronização numa só transação, ler posições), C3 (CRUD da topologia), C4 (escalas, atribuições), C5 (previsões), C6 (anomalias, indicadores, regras, alertas), C0 (projeções de leitura, utilizadores, sessões).
**Feito quando:** cada operação tem um teste de integração contra o MySQL do Compose.

---

### E4 — C2 Estado Virtual

#### T18 · Aplicação dos eventos ao estado · MVP · G
**Depende de:** T13, T17
**Fazer:**
- Consumir `eventos-validados` e aplicar uma máquina de estados por espaço (OCUPACAO → OCUPADO, LIBERTACAO → LIVRE; ENTRADA/SAIDA atualizam a ocupação global do parque).
- Numa **única transação**: inserir em `evento_processado` (a PK rejeita duplicados), atualizar `estado_espaco` e `sincronizacao_fonte`, e guardar `topico/particao/posicao`.
- Ignorar eventos mais antigos do que `ultimo_evento_em` desse espaço.
- **Invariante do RNF06:** a ocupação global nunca é negativa nem ultrapassa a capacidade. Uma violação gera uma anomalia e não altera o estado.
- Publicar em `estado` só depois do *commit*; *commit* do *offset* Kafka no fim.
- Medir a latência `recebido_em → aplicado` (para o RNF01).

**Feito quando:** com o cenário de demonstração, o estado na base de dados coincide com o estado esperado calculado pelo simulador; um evento duplicado não produz uma segunda atualização.

#### T19 · Recuperação e reconstrução · MVP · M
**Depende de:** T18, T06 (retenção infinita)
**Fazer:**
- Ao arrancar, retomar a partir da última posição aplicada por partição.
- Comando `--reconstruir`: apaga a projeção e volta a ler `eventos-validados` desde o início. É a prova do event sourcing (RNF03, RNF06).

**Feito quando:** `docker compose stop c2-estado-virtual`, mais eventos, `start` → o estado converge sem perdas; `--reconstruir` produz exatamente o mesmo estado.

#### T20 · Vigilante de sincronização · MVP · P
**Depende de:** T18
**Fazer:** um temporizador marca uma fonte como `DESATUALIZADO` ao fim de X s sem eventos e `INDISPONIVEL` ao fim de Y s, com X e Y configuráveis por tipo de fonte. Mantém o último estado válido e publica a alteração em `estado`.
**Feito quando:** com `--falha-fonte`, o espaço aparece desatualizado no mapa sem perder o último estado.

---

### E5 — C3 Topologia

#### T21 · Topologia, validador e publicação · MVP · M
**Depende de:** T05, T07, T17
**Fazer:**
- Carregar a topologia de referência na primeira execução.
- Comandos do Gestor (via `comandos-gestor`): criar ou editar cais, lugares, sensores e atuadores; ativar e desativar; mudar o estado operacional.
- Validador (O2.4.1.c): identificadores únicos, sensor ligado a um espaço existente, capacidades positivas, impossibilidade de apagar um espaço com atribuição ativa.
- Publicar cada alteração em `configuracao` (chave = id, com `versao`). Os outros serviços atualizam-se sem reinício (RNF09).

**Feito quando:** fechar um cais na interface faz com que o C4 deixe de o propor, sem reiniciar nenhum serviço.

---

### E6 — C0 Gateway e aplicação do Gestor

#### T22 · Gateway HTTP e API · MVP · M
**Depende de:** T04, T03
**Fazer:**
- Servir `web/` e uma API REST em `/api/...`, documentada em `api/openapi.yaml` (RNF08).
- Escritas: traduzir o pedido HTTP num `comandos-gestor` com `correlacao_id` e esperar pela resposta em `respostas-gestor`, com *timeout*.
- Leituras: a partir do modelo de leitura (T24).
- Atualizações em tempo real para o browser com Server-Sent Events (`/api/stream`).

**Feito quando:** a especificação OpenAPI é válida e todos os endpoints do MVP respondem segundo ela.

#### T23 · Autenticação e sessões · MVP · M
**Depende de:** T22, T17
**Fazer (RNF04):**
- Login com utilizadores criados na instalação (palavra-passe com bcrypt).
- Cookie de sessão `HttpOnly`, `Secure` e `SameSite=Strict`.
- Expiração por inatividade configurável (ex.: 15 min).
- Todos os endpoints `/api` exigem sessão; as escritas exigem o papel Gestor.
- Registo de quem fez cada alteração (auditabilidade, Tabela 22).
- HTTPS com certificado autoassinado no Compose (MVP+).

**Feito quando:** sem sessão, a API devolve 401; após o tempo de inatividade, a sessão expira; cada comando fica registado com o utilizador.

#### T24 · Modelo de leitura (projeções) · MVP · M
**Depende de:** T18, T17
**Fazer:** consumir `estado`, `alocacoes`, `alertas`, `previsoes` e `indicadores`, atualizar o esquema `leitura` (idempotente, com `posicao_topico`) e enviar as alterações para o SSE. As consultas do Gestor nunca bloqueiam a escrita do estado (RNF01).
**Feito quando:** reiniciar o C0 reconstrói as projeções e o mapa volta a mostrar o estado certo.

#### T25 · Aplicação web do Gestor (HTML/CSS/JS) · MVP · G
**Depende de:** T22, T24
**Fazer (RNF07: estados, indicadores e alertas claramente distintos):**
- Página de login.
- **Mapa ou grelha do terminal**: cais e lugares com cor e ícone por estado (livre, ocupado, atribuído, desconhecido, desatualizado). A cor nunca é o único sinal.
- Painel de alertas (severidade, reconhecer).
- Painel de alocações: propostas de realocação com o botão **Confirmar** ou **Rejeitar**.
- Indicadores principais e um gráfico da previsão de ocupação.
- Formulário de edição da topologia.
- Página do condutor (`/condutor`) com o cais atribuído, que concretiza o O2.1.2.i como atuação digital.

**Feito quando:** o cenário de demonstração completo faz-se só pela interface, sem consola.

---

### E7 — C4 Alocação (e C8 Atuação)

#### T26 · Motor de atribuição · MVP · G
**Depende de:** T14, T18, T21
**Fazer:**
- Lógica de decisão como **funções puras** num pacote `internal/alocacao`, sem Kafka nem base de dados, para que o C7 a possa reutilizar (T35).
- O temporizador interno, a cada N s, olha para as chegadas no horizonte (ex.: 30 min) e escolhe um cais livre e compatível (tipo de viatura, comprimento, estado operacional), com uma heurística simples e documentada (ex.: o cais compatível com menor sobra de comprimento).
- Registar a atribuição (PROPOSTA → ATIVA) e publicar em `alocacoes`.

**Feito quando:** com a escala de exemplo, todas as chegadas recebem um cais compatível, e há testes unitários da heurística.

#### T27 · Conflitos, realocação e libertação · MVP · G
**Depende de:** T26
**Fazer:**
- **Conflito**: espaço ainda ocupado depois do `fim_previsto`, com uma chegada atribuída a esse espaço dentro do horizonte. Publica um alerta e uma **proposta de realocação** com a alternativa.
- O Gestor confirma ou rejeita (comando via C0). A decisão fica registada com `decidido_por` e `substitui_id`.
- Libertação: um evento LIBERTACAO termina a atribuição.
- «Fim da reserva com presença física»: termina a atribuição temporal **sem** libertar o espaço (Tabela 4.5).
- O condutor é informado na página `/condutor`.

**Feito quando:** os passos 3 a 5 do cenário de demonstração funcionam.

#### T28 · Comandos de sinalização (só se o C8 ficar em T01) · MVP+ · M
**Depende de:** T27, T01
**Fazer:** padrão *outbox*: gravar `comando_sinalizacao` como PENDENTE, publicar em `comandos-atuacao` e preencher `publicado_em`; ao arrancar, republicar os pendentes; tratar `confirmacoes-atuacao` (CONFIRMADO, FALHADO); expirar os comandos fora da validade.
**Feito quando:** matar o C4 entre gravar e publicar não perde o comando.

#### T29 · C8 Atuação e emulador do gateway de sinalização · MVP+ · M
**Depende de:** T28
**Fazer:**
- C8: consome `comandos-atuacao`; **recusa** um comando cujo atuador não exista em `topologia.atuador` ou não seja do tipo SINALIZACAO (guarda do RNF12); envia ao emulador; publica a confirmação com `estado_lido` e `latencia_ms`.
- `cmd/emulador-gateway`: servidor HTTP que simula painéis de sinalização, com atrasos e falhas configuráveis e uma página simples com o estado de cada painel.

**Feito quando:** um comando para um id de cancela é RECUSADO; os painéis do emulador mostram o cais atribuído.

---

### E8 — C5 Previsão

#### T30 · Previsão de lotação simples · MVP · M
**Depende de:** T14, T18
**Fazer:**
- O temporizador calcula a ocupação prevista a 15, 30 e 60 min: ocupação atual + chegadas previstas − partidas previstas (escala), limitada à capacidade.
- Grava em `registo_previsao`, publica em `previsoes` e assinala o risco de saturação (ex.: > 90%).
- Corre fora do caminho dos eventos, sem bloquear consultas (RNF01).
- Documentar o modelo e as suas limitações; um modelo histórico fica para Pós.

**Feito quando:** o gráfico de previsão aparece no painel e um teste com uma escala conhecida dá o valor esperado.

---

### E9 — C6 Gestão de Indicadores

#### T31 · Indicadores de utilização · MVP · M
**Depende de:** T18, T27
**Fazer:** taxa de ocupação por cais e por zona, tempo médio de permanência, entradas e saídas por hora, atribuições e realocações por dia, anomalias por fonte. Cálculo periódico, persistência em `indicador_utilizacao` e publicação em `indicadores`; comparação entre períodos (O3.1.2.c).
**Feito quando:** os valores mostrados coincidem com os calculados à mão para o cenário de demonstração.

#### T32 · Regras de alerta e alertas emitidos · MVP · M
**Depende de:** T31, T30
**Fazer:**
- Modelo de regra: métrica, operador, limiar, duração mínima, severidade, versão.
- Avaliador com temporizador; registo em `alerta_emitido` e publicação em `alertas`; sem repetições enquanto a condição se mantiver.
- Regras de origem: ocupação > 90%, saturação prevista, fonte indisponível, conflito de cais, taxa de anomalias elevada.
- CRUD das regras pelo Gestor, com nova versão em cada alteração.

**Feito quando:** cada regra de origem dispara no cenário certo do simulador e aparece no painel.

#### T33 · Registo de anomalias · MVP · P
**Depende de:** T12
**Fazer:** consumir `anomalias` e gravar em `indicadores.anomalia_evento`; endpoint de consulta com filtro por fonte e período (rastreabilidade, Tabela 16).
**Feito quando:** cada evento rejeitado pelo C1 é consultável com o motivo.

#### T34 · Exportação anonimizada e prazo de conservação · MVP+ · M
**Depende de:** T31
**Fazer (RNF05, RNF08):**
- Exportação CSV e JSON de indicadores e movimentos, com `viatura_id` pseudonimizado (HMAC com segredo) ou removido.
- Registo de auditoria (quem, quando, o quê).
- Tarefa periódica que apaga ou anonimiza `viatura_id` com mais de N dias.

**Feito quando:** nenhum ficheiro exportado contém um `viatura_id` em claro e cada exportação fica auditada.

---

### E10 — C7 Simulação

#### T35 · Simulação isolada e reproduzível · MVP+ · G
**Depende de:** T26, T05
**Fazer:**
- Criar um cenário (semente, parâmetros: ex. chegadas × 1,5, CAIS02 fechado) e guardar a fotografia de partida lendo tópicos compactados ou cópias, **só em leitura**, com as `posicoes_lidas`.
- Simulação de eventos discretos que reutiliza `internal/alocacao` (T26).
- Resultados em `mysql-simulacao`, publicação em `simulacao-resultados` e comparação com o cenário de referência.
- **RNF10:** o C7 não tem credenciais da instância operacional nem permissão de escrita nos tópicos de operação.
- **RNF11:** um teste corre o mesmo cenário duas vezes e compara os resultados byte a byte.

**Feito quando:** o Gestor corre e compara dois cenários na interface e o estado real não muda.

---

### E11 — Integração, qualidade e entrega

#### T36 · Testes de integração ponta a ponta · MVP · G
**Depende de:** M-B concluído
**Fazer:** testes `go test -tags=integracao` que levantam o Compose, correm cenários do simulador com semente fixa e verificam o estado, os alertas e as atribuições. Um teste por linha da Tabela 4.5 e um para o cenário de demonstração completo. Correm na CI, num *job* separado.
**Feito quando:** `make test-integracao` passa de forma estável (3 execuções seguidas).

#### T37 · Observabilidade e verificação do RNF01 · MVP · P
**Depende de:** T18
**Fazer:** definir um objetivo numérico para o RNF01 (ex.: p95 de `recebido_em → estado publicado` < 1 s com 50 eventos/s); expor contadores por serviço (eventos processados, rejeitados, latência) num `/metricas` simples; medir com o simulador acelerado.
**Feito quando:** existe um valor medido, registado e comparado com o objetivo.

#### T38 · Segurança do Kafka (SASL e ACL) · Pós · M
**Depende de:** MVP concluído
**Fazer:** ativar SASL/SCRAM e ACL por serviço, de acordo com a tabela de tópicos (quem publica e quem subscreve). Torna o RNF10 e o RNF12 verificáveis na própria infraestrutura (ex.: o C7 não consegue publicar em `estado`).
**Feito quando:** um teste confirma que o C7 é recusado ao publicar num tópico operacional.

#### T39 · Guião de demonstração e documentação · MVP · P
**Depende de:** T36
**Fazer:** `docs/demo.md` com os passos do cenário da secção 2 e os comandos exatos; atualizar `INFRA.md` e o README; gravar um vídeo curto de cópia de segurança para a apresentação.
**Feito quando:** alguém fora da equipa faz a demonstração só com o guião.

#### T40 · Alinhar o relatório com a implementação · MVP · M
**Depende de:** T01, implementação
**Fazer:** atualizar as Tabelas 27 (componentes), 28 (tópicos), 29 (radar: Go 1.27, papel do C9) e 30 (rastreabilidade), o diagrama de componentes e o de implementação; corrigir as legendas «Figura X» e a numeração das tabelas em falta (4, 6, 8); acrescentar o RNF12 reformulado, se for o caso.
**Feito quando:** cada componente, tópico e tabela do repositório aparece no relatório, e vice-versa.

---

## 6. Rastreabilidade RNF → tarefas

| RNF | Tarefas que o concretizam | Como se demonstra |
|---|---|---|
| RNF01 Desempenho | T18, T24, T30, T37 | Latência p95 medida |
| RNF02 Fiabilidade | T12, T13, T15, T18, T33 | Falhas injetadas não alteram o estado |
| RNF03 Disponibilidade | T14, T19, T20 | Paragem do C2 e de uma fonte |
| RNF04 Segurança | T23, T38 | 401 sem sessão, expiração |
| RNF05 Privacidade | T34 | Exportação sem `viatura_id` |
| RNF06 Integridade | T16, T18, T19 | Transação única, capacidade nunca ultrapassada, reconstrução idêntica |
| RNF07 Usabilidade | T25 | Estados distintos no mapa |
| RNF08 Interoperabilidade | T03, T22, T34 | OpenAPI válida, CSV/JSON |
| RNF09 Manutenibilidade | T02, T04, T21 | Topologia alterada sem reinício; CI |
| RNF10 Isolamento | T35, T38 | Estado real inalterado após simular |
| RNF11 Reprodutibilidade | T08, T35 | Mesma semente → mesmos resultados |
| RNF12 Atuação física | T01, T11, T29, T38 | C1 só recebe; C8 recusa comandos a cancelas |

---

## 7. Proposta de divisão em seis frentes

| Frente | Tarefas | Observação |
|---|---|---|
| 1. Fundações e dados | T01*, T02, T03, T04, T05, T06, T16, T17 | Bloqueia todos os outros nas semanas 1–2: atribuir à pessoa com mais experiência em Go |
| 2. Aquisição e dados de teste | T07, T08, T09, T11–T15, T10 | Pode começar o simulador logo com T03 |
| 3. Estado e topologia | T18, T19, T20, T21 | Núcleo do gémeo |
| 4. Gateway e interface | T22, T23, T24, T25, T39 | Pode começar a interface com dados falsos |
| 5. Alocação e atuação | T26, T27, T28, T29 | T26 desenhado como funções puras desde o início |
| 6. Previsão, indicadores e simulação | T30–T35 | T35 só depois de T26 |
| Todos | T01, T36, T37, T40 | T01 numa reunião de equipa logo no início |
