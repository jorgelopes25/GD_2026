# Infraestrutura do protótipo — Pentágono TwinPark

## Primeira vez
```bash
cp .env.example .env          # e mudar as palavras-passe (o .env nunca vai para o Git)
make up                       # cria as palavras-passe do Kafka no .env e arranca os contentores
make ps                       # kafka e mysql-* «healthy»; kafka-init «exited (0)»
docker compose logs kafka-init
make verificar
```

## O que arranca
| Contentor | Porta no Mac | Função |
|---|---|---|
| kafka | 9094 | Kafka 4.3.1, um nó KRaft; tópicos com 2 partições |
| kafka-init | — | cria os 16 tópicos da Tabela 28, os utilizadores e as ACL, e termina |
| mysql-operacional | 3306 | esquemas estado_virtual, topologia, alocacao, previsao, indicadores, leitura; utilizador c9 |
| mysql-simulacao | 3307 | esquema simulacao; utilizador c7 |

Dentro do Docker, os serviços usam `kafka:9092` e `mysql-operacional:3306`. O Kafka pede utilizador e palavra-passe em qualquer das portas, e cada serviço só acede aos seus tópicos: ver [docs/seguranca_kafka.md](docs/seguranca_kafka.md).

## Comandos úteis
```bash
make topicos                                     # tópicos e partições
bash scripts/kafka.sh ler estado                 # mensagens de um tópico
bash scripts/kafka.sh atraso                     # lag dos grupos de consumidores
docker compose exec mysql-operacional mysql -uroot -p    # consola MySQL
make reset                                       # apagar tudo e recomeçar (os scripts SQL voltam a correr)
make help                                        # todos os atalhos do Makefile
```

## Estrutura
- `cmd/<serviço>/` — um `main.go` por serviço (C0 a C9, simulador, emulador do gateway)
- `internal/mensagens/` — estruturas Go das mensagens de cada tópico (contrato comum)
- `sql/` — esquemas MySQL (Anexo A.3); só correm quando o volume é criado
- `scripts/` — tópicos, utilizadores e ACL do Kafka, atalhos, demonstração e testes de integração
- `web/` — HTML, CSS e JS do Gestor, servidos pelo C0
- `Dockerfile` — imagem de qualquer serviço: `docker build --build-arg SERVICO=c1-aquisicao .`

## Serviços (perfis do Compose)
O `compose.yaml` tem uma entrada por serviço Go, todas com o mesmo Dockerfile (`SERVICO` = pasta em `cmd/`). Todos respondem a `/saude` e `/metricas` na porta 8000, dentro do contentor.

| Serviço | Perfil | Porta no Mac | Função |
|---|---|---|---|
| c0-gateway | — | 8080 | aplicação do Gestor, API REST, SSE, ecrã do condutor |
| c1-aquisicao | — | 8081/tcp, 9000/udp, 9001/udp | eventos por HTTP e UDP; ZIG SIM na 9001 |
| c2-estado-virtual | — | — | estado de cada espaço e do parque |
| c3-topologia | — | — | carrega e publica a topologia de `dados/` |
| c4-alocacao | — | — | atribuição, conflitos, realocação, comandos aos painéis |
| c5-previsao | — | — | previsão de lotação |
| c6-gestao-indicadores | — | — | indicadores, anomalias, alertas |
| c8-atuacao | — | — | envia os comandos aos painéis (precisa do `emulador-gateway`) |
| c9-acesso-dados | — | — | único com acesso ao `mysql-operacional`; 2 réplicas |
| c7-simulacao | — | — | simulações «e se», isoladas; único com acesso ao `mysql-simulacao` |
| simulador | `teste` | 8090 | mundo físico simulado e escala horária |
| emulador-gateway | `teste` | 8095 | painéis de sinalização emulados |

```bash
docker compose up -d --build                    # infraestrutura e serviços, sem simulador nem emulador
docker compose --profile teste up -d --build    # o mesmo, mais o simulador e o emulador
docker compose --profile teste stop simulador   # para o mundo físico
docker compose --profile teste down             # para tudo e mantém os dados
bash scripts/demo.sh                            # prepara a demonstração (apaga os dados)
```

- `docker compose down` e `make down` não param os contentores do perfil `teste`. Para isso, é preciso `--profile teste`.
- Os comandos aos painéis dependem de `SINALIZACAO_ATIVA` no `c4-alocacao`. O `scripts/demo.sh` liga-os com `scripts/compose.demo.yaml`.

Os segredos (`GESTOR_PALAVRA_PASSE`, `SEGREDO_PSEUDONIMIZACAO`, `C7_DB_PASSWORD`, `C9_DB_PASSWORD`, `KAFKA_SENHA_*`) vêm do `.env`. Nunca vão para o `compose.yaml`. O C0 recusa arrancar com `GESTOR_PALAVRA_PASSE` vazia ou igual a `mudar-isto`, e o C1 com um `SEGREDO_PSEUDONIMIZACAO` de menos de 32 caracteres.
