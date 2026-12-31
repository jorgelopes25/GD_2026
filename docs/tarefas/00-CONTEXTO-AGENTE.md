# Contexto obrigatório para qualquer agente que execute uma tarefa

Lê este documento **inteiro** antes de abrires o documento da tua tarefa (`Tnn-*.md`). Ele fixa nomes, contratos e regras que todas as tarefas partilham. Se o documento da tarefa contradisser este, vale o da tarefa. Se `docs/decisoes.md` contradisser ambos, vale `docs/decisoes.md`.

---

## 1. O projeto em 10 linhas

O **Pentágono TwinPark** é um gémeo digital do Centro Coordenador de Transportes de Braga (terminal de autocarros). Sensores de vaga, cancelas e GPS produzem eventos; o gémeo valida-os, mantém o estado virtual de cada cais e lugar, atribui cais às chegadas previstas na escala horária, prevê a lotação, calcula indicadores, emite alertas e corre simulações isoladas. O Gestor usa uma aplicação web.

Arquitetura (derivada pelo método CRAFT): **orientada a eventos** (Kafka) como padrão principal, **CQRS com event sourcing** leve (o tópico `eventos-validados` é a origem do estado) e **pipes and filters** dentro da aquisição. Um serviço Go por componente, tudo em Docker Compose, MySQL para persistência.

Os dados usados no protótipo são **fictícios**. Nunca inventes dados apresentados como reais do CCTB.

## 2. Stack e repositório

| Item | Valor |
|---|---|
| Linguagem | Go 1.27 (`go.mod`: `module github.com/grupo4/pentagono-twinpark`) |
| Kafka | Apache Kafka 4.3.1, KRaft, 1 nó, cliente **franz-go** (`github.com/twmb/franz-go/pkg/kgo`, `kadm`) |
| Base de dados | MySQL 9.7, driver `github.com/go-sql-driver/mysql`, DSN sempre com `parseTime=true&loc=UTC` |
| Web | HTML, CSS e JavaScript sem framework nem passo de compilação, embebidos no binário do C0 |
| Contentores | `Dockerfile` único (`--build-arg SERVICO=<pasta em cmd/>`), `compose.yaml` |
| Dependências autorizadas | biblioteca padrão, franz-go (incl. `pkg/sasl/scram`), go-sql-driver/mysql, `golang.org/x/crypto/bcrypt`. **Qualquer outra: para e pergunta.** |

Estrutura de pastas (alvo):

```
cmd/<serviço>/          main.go + ficheiros do serviço (package main)
internal/mensagens/     contratos das mensagens (T03)
internal/config/        variáveis de ambiente (T04)
internal/registo/       logging slog JSON (T04)
internal/relogio/       relógio real e falso para testes (T04)
internal/kafka/         produtor, consumidor, leitura de tópicos compactados (T04)
internal/servico/       arranque, paragem, /saude, /metricas (T04)
internal/pedidoresposta/ pedido/resposta genérico sobre Kafka (T16)
internal/acessobd/      cliente do C9 (T16)
internal/gestor/        cliente e servidor de comandos do Gestor (T22)
internal/alocacao/      lógica pura de atribuição, partilhada por C4 e C7 (T26)
internal/metricas/      contadores e latências (T04, T37)
web/                    package web: embed.go + index.html, css/, js/ (T25)
dados/                  topologia e escalas de referência (T07)
cenarios/               cenários do simulador em JSON (T08)
sql/operacional/, sql/simulacao/  esquemas
teste/integracao/       testes ponta a ponta com build tag `integracao` (T36)
docs/                   decisoes.md, contratos.md, tarefas/
```

## 3. Componentes (arquitetura por omissão)

Até `docs/decisoes.md` dizer o contrário, segue-se a arquitetura que **já está no repositório** (não a do PDF do M2):

| Pasta | Componente | Pacote 4SRS | Responsabilidade |
|---|---|---|---|
| `c0-gateway` | C0 Gateway e Aplicação do Gestor | transversal | HTTP, autenticação, sessões, web, projeções de leitura, SSE |
| `c1-aquisicao` | C1 Aquisição | P1 | receção UDP/HTTP, validação, deduplicação, ordenação, publicação; adaptador de escalas |
| `c2-estado-virtual` | C2 Estado Virtual | P2 | aplica eventos ao estado, sincronização das fontes |
| `c3-topologia` | C3 Topologia | P3 | cais, lugares, sensores, cancelas, atuadores; validador |
| `c4-alocacao` | C4 Alocação | P4 | atribuição, conflitos, realocação, libertação, comandos de sinalização |
| `c5-previsao` | C5 Previsão | P5 | previsão de lotação |
| `c6-gestao-indicadores` | C6 Gestão de Indicadores | P6 | indicadores, anomalias, regras de alerta, alertas, exportação |
| `c7-simulacao` | C7 Simulação | P7 | cenários isolados e reproduzíveis |
| `c8-atuacao` | C8 Atuação | — | envia comandos **só** a painéis de sinalização (emulados) |
| `c9-acesso-dados` | C9 Acesso a Dados | — | **único** com credenciais da instância MySQL operacional |
| `simulador` | Simulador de eventos | teste | gera eventos físicos e serve a escala horária |
| `emulador-gateway` | Emulador do gateway de sinalização | teste | simula os painéis que o C8 comanda |

Regras estruturais (não as quebres):
- **Só o C9** se liga à instância `mysql-operacional`. Os outros pedem por `pedidos-bd` / `respostas-bd` através de `internal/acessobd`.
- **Só o C7** se liga a `mysql-simulacao`, e nunca à operacional.
- **Nenhum componente envia nada a sensores, cancelas ou GPS** (RNF12). A única saída para "equipamento" é C8 → emulador de sinalização, e só para atuadores do tipo `SINALIZACAO`.
- O Gestor fala **só** com o C0. O C0 traduz escritas em `comandos-gestor` e lê de projeções próprias.

## 4. Tópicos Kafka

Todos com 2 partições. Mensagens sempre dentro do envelope (secção 5).

| Tópico | Publica | Subscreve | Chave | `tipo` da mensagem |
|---|---|---|---|---|
| `eventos-validados` (retenção infinita) | C1 | C2, C6 | `espaco_id` | `evento_validado` |
| `anomalias` | C1, C2 | C6 | `fonte_id` (ou `espaco_id` se não houver fonte) | `anomalia` |
| `escalas` | C1 | C4, C5, C6, C7 | `servico_id` | `escala` |
| `configuracao` (compactado) | C3 | C0, C1, C2, C4, C5, C6, C7, C8 | `<TIPO>:<id>`, ex. `ESPACO:CAIS03` | `elemento_configuracao` |
| `estado` | C2 | C0, C4, C5, C6, C7 | `espaco_id`, ou `PARQUE:<parque_id>` | `estado_espaco`, `estado_parque` |
| `previsoes` | C5 | C0, C6 | `TIPO:<tipo_espaco>` | `previsao` |
| `alocacoes` | C4 | C0, C6 | `espaco_id` | `evento_alocacao` |
| `alertas` | C6 | C0 | `alerta_id` | `alerta` |
| `indicadores` | C6 | C0 | `<nome>|<ambito>` | `indicador` |
| `comandos-gestor` | C0 | C3, C4, C6, C7 | `correlacao_id` | `comando_gestor` |
| `respostas-gestor` | C3, C4, C6, C7 | C0 | `<origem>/<instancia>` do pedido | `resposta_gestor` |
| `pedidos-bd` | C0, C2–C6 | C9 | chave de ordenação do pedido (ex. `espaco_id`) ou `pedido_id` | `pedido_bd` |
| `respostas-bd` | C9 | quem pediu | `<origem>/<instancia>` | `resposta_bd` |
| `comandos-atuacao` (compactado) | C4 | C8 | `atuador_id` | `comando_atuacao` |
| `confirmacoes-atuacao` | C8 | C4 | `atuador_id` | `confirmacao_atuacao` |
| `simulacao-resultados` | C7 | C0 | `cenario_id` | `resultado_simulacao` |

Encaminhamento de `comandos-gestor` pelo prefixo do nome do comando: `topologia.*` → C3, `alocacao.*` → C4, `indicadores.*`, `regras.*`, `alertas.*`, `exportacao.*` → C6, `simulacao.*` → C7. Cada componente consome com o seu próprio grupo e ignora (com *commit*) os comandos que não lhe pertencem.

## 5. Envelope e contratos

Todas as mensagens Kafka são JSON com este envelope (definido em `internal/mensagens`, tarefa T03):

```json
{
  "mensagem_id": "01JF...",          // único (UUIDv7 ou ULID gerado com crypto/rand)
  "tipo": "evento_validado",
  "versao_esquema": 1,
  "origem": "c1-aquisicao",
  "instancia": "c1-aquisicao-7f9c",  // hostname do contentor
  "correlacao_id": "",               // preenchido em pedidos/respostas e comandos
  "criado_em": "2026-12-17T10:30:00.123Z",
  "payload": { ... }
}
```

Nomes de tipos Go que as tarefas usam (todos em `internal/mensagens`): `Envelope`, `EventoFisico`, `EventoValidado`, `Anomalia`, `Escala`, `ElementoConfiguracao`, `Espaco`, `Fonte`, `Atuador`, `Parque`, `EstadoEspacoMsg`, `EstadoParqueMsg`, `Previsao`, `EventoAlocacao`, `Atribuicao`, `Alerta`, `Indicador`, `ComandoGestor`, `RespostaGestor`, `PedidoBD`, `RespostaBD`, `ComandoAtuacao`, `ConfirmacaoAtuacao`, `ResultadoSimulacao`. Os campos exatos estão na T03. **Não cries structs paralelas noutros pacotes para mensagens Kafka.**

## 6. Convenções de código

- Identificadores, comentários, mensagens de log e de erro **em português**, sem acentos nos identificadores (`espacoID`, `ultimoEventoEm`). Segue o estilo de `cmd/verificar-infra/main.go`.
- JSON em `snake_case`. Datas sempre **UTC**, `time.Time` serializado em RFC 3339 com milissegundos. Na base de dados, `DATETIME(3)` em UTC.
- Toda a lógica que depende do tempo recebe um `relogio.Relogio` (nunca `time.Now()` direto fora de `main.go` e do relógio real).
- Lógica de domínio em funções puras, testáveis sem Kafka nem MySQL. Os ficheiros `main.go` só ligam as peças.
- Logs com `log/slog` em JSON (`internal/registo`), sempre com `servico` e, quando existir, `correlacao_id`, `evento_id`, `espaco_id`.
- Erros: `fmt.Errorf("contexto: %w", err)`; nunca `panic` fora de `main` no arranque.
- Configuração só por variáveis de ambiente (`internal/config`), com valores por omissão que funcionem em `go run` no Mac (`KAFKA_BROKERS=localhost:9094`).
- Concorrência: um *goroutine* por consumidor; estado partilhado protegido por `sync.Mutex` ou detido por um só *goroutine*.
- Nenhum SQL é construído a partir do conteúdo de mensagens. O C9 só executa operações com nome, de uma lista fechada, com parâmetros `?`.

### Variáveis de ambiente comuns

| Variável | Omissão (Mac) | No Compose |
|---|---|---|
| `KAFKA_BROKERS` | `localhost:9094` | `kafka:9092` |
| `KAFKA_UTILIZADOR`, `KAFKA_SENHA` | o nome do serviço, com `KAFKA_SENHA_<SERVICO>` do `.env` | um utilizador por serviço (ver `docs/seguranca_kafka.md`) |
| `NIVEL_LOG` | `info` | `info` |
| `PORTA_SAUDE` | `0` (porta aleatória, para vários serviços no Mac) | `8000` |
| `INSTANCIA` | hostname | hostname do contentor |

Cada tarefa lista as variáveis específicas do seu serviço.

### Portas

| Serviço | Porta |
|---|---|
| C0 | 8080 (HTTP/HTTPS) |
| C1 | 8081/tcp (HTTP `POST /eventos`), 9000/udp (eventos JSON), 9001/udp (ZIG SIM) |
| simulador | 8090 (`GET /escalas`, controlo) |
| emulador-gateway | 8095 |
| todos | 8000 (`/saude`, `/metricas`) dentro do contentor |

## 7. Ficheiros SQL

- Os ficheiros `01`–`07` já correram nos volumes existentes. **Não os edites.** Alterações vão em ficheiros novos com números reservados:
  - T05: `08_controlo.sql`, `09_permissoes_controlo.sh`, `10_topologia_extra.sql`, `11_estado_extra.sql`, `12_alocacao_extra.sql`, `13_indicadores_extra.sql`, `14_leitura_extra.sql`, `sql/simulacao/03_simulacao_extra.sql`
  - T32: `15_regras_iniciais.sql`
- Os scripts só correm quando o volume é criado: depois de acrescentar um, corre `make reset` (ou `docker compose down -v && docker compose up -d`).
- Cada tabela tem um comentário com o componente dono e o objeto 4SRS.

## 8. Como trabalhar (regras para o agente)

1. **Lê** este documento, o documento da tua tarefa, `docs/decisoes.md` (se existir), `docs/contratos.md` (se existir) e o código das tarefas de que dependes.
2. **Verifica as pré-condições** listadas na tarefa. Se uma dependência não estiver feita (ficheiros ou funções em falta), **para e reporta**. Não implementes tarefas de outros, nem "versões provisórias" delas.
3. Cria um ramo a partir de `main`: `tarefa/Tnn-<descricao-curta>`. Faz *commits* pequenos com mensagem `Tnn: <o que mudou>`. **Não faças push nem merge** a menos que o humano o peça.
4. Não alteres ficheiros fora do âmbito da tarefa, exceto: `go.mod`/`go.sum`, `compose.yaml` quando a tarefa o pede, `docs/contratos.md` quando mudas um contrato (e nesse caso diz isso no relatório final), e `docs/tarefas/ESTADO.md`.
5. Se encontrares uma ambiguidade que muda o comportamento visível, escolhe a opção mais simples que cumpra os critérios de aceitação, regista-a em `docs/decisoes.md` como `PROPOSTA` e menciona-a no relatório.
6. Nunca escrevas segredos no repositório. Palavras-passe novas vão para `.env.example` com valor de exemplo `mudar-isto`.

### Definição de "feito" (para todas as tarefas)

```bash
gofmt -l . | (! grep .)          # nenhum ficheiro por formatar
go vet ./...
go build ./...
go test ./...
```

mais todos os comandos da secção **Verificação** da tarefa, com o resultado esperado. Atualiza a linha da tarefa em `docs/tarefas/ESTADO.md` (estado, ramo, data).

### Relatório final (o que devolves ao humano)

1. O que foi feito (lista de ficheiros criados ou alterados).
2. Resultado de cada comando de verificação (copiar a saída relevante).
3. Decisões tomadas e registadas como `PROPOSTA`.
4. O que ficou por fazer ou o que falhou, sem esconder nada.

## 9. Infraestrutura

```bash
make up            # ou: docker compose up -d
make verificar     # ou: go run ./cmd/verificar-infra
bash scripts/kafka.sh ler <tópico>
bash scripts/kafka.sh atraso
docker compose exec mysql-operacional mysql -uroot -p
make reset         # apaga volumes e recria (os scripts SQL voltam a correr)
```

## 10. Cenário de demonstração (a meta de tudo)

1. Simulador arranca com a topologia de referência e a escala do cenário `cenarios/demo.json`.
2. O mapa mostra cais e lugares a mudar de estado em tempo real.
3. O serviço `S010` ocupa o `CAIS03` e não sai à hora prevista; o serviço `S011` tem o `CAIS03` como cais preferido e chega 4 minutos depois.
4. O C4 deteta o conflito, o C6 emite um alerta e o C4 propõe o `CAIS04`.
5. O Gestor confirma a realocação na web; a decisão fica registada.
6. Duplicados, eventos fora de ordem, inválidos e de um sensor desconhecido não alteram o estado e aparecem como anomalias.
7. O `SENSOR-LUG007` deixa de comunicar e o lugar aparece "desatualizado" com o último estado válido.
8. O C2 é parado e reiniciado e o estado recupera sozinho.

O cenário de demonstração corre **em tempo real** (cerca de 15 minutos). Os horizontes dos serviços são configuráveis por variáveis de ambiente para caberem nesse tempo.
