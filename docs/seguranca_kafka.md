# Segurança do Kafka (T38)

Cada serviço entra no Kafka com o seu utilizador e só usa os tópicos de que precisa. Tudo o resto é recusado pelo broker. Isto prova na própria infraestrutura duas regras do projeto:

- **RNF10:** o C7 (simulação) não consegue escrever em nenhum tópico de operação.
- **RNF12:** só o C4 publica comandos de atuação e só o C8 os lê.

## Primeira vez

```bash
cp .env.example .env                # se ainda não existir
bash scripts/segredos_kafka.sh      # cria no .env as palavras-passe do Kafka que faltarem
docker compose up -d --build
```

`make up`, `make up-teste`, `make reset`, `scripts/demo.sh` e `scripts/test_integracao.sh` já correm o segundo passo. Os dados do Kafka anteriores à T38 mantêm-se: não é preciso apagar volumes.

## Listeners

| Listener | Endereço | Autenticação | Quem usa |
|---|---|---|---|
| `CONTROLLER` | `127.0.0.1:9093`, dentro do contentor | não | o controlador KRaft |
| `INTERBROKER` | `127.0.0.1:9091`, dentro do contentor | não | o próprio broker, o healthcheck, o `kafka-init` e `scripts/kafka.sh` |
| `INTERNA` | `kafka:9092`, rede do Docker | SASL/SCRAM-SHA-512 | os serviços |
| `EXTERNA` | `localhost:9094`, no Mac | SASL/SCRAM-SHA-512 | `go run`, testes e ferramentas |

Os dois listeners sem autenticação só escutam em `127.0.0.1` dentro do contentor. Nenhum outro contentor, nem o Mac, lhes chega. Quem entra por eles é `User:ANONYMOUS`, que é superutilizador porque o broker precisa de falar consigo próprio (D14). O `kafka-init` partilha a rede do contentor do Kafka e por isso consegue criar os utilizadores antes de existir qualquer palavra-passe.

## Utilizadores

Há um por serviço, com o nome da pasta em `cmd/`, e o `admin`. A palavra-passe de cada um está no `.env`, em `KAFKA_SENHA_<SERVICO>`: a de `c1-aquisicao` é `KAFKA_SENHA_C1_AQUISICAO`. O `scripts/criar_utilizadores_kafka.sh` grava-as no broker em cada arranque e recusa valores vazios ou iguais a `mudar-isto`.

O `admin` é superutilizador. Só o usam as ferramentas do Mac (`verificar-infra`, `medir-c9`, `medir-desempenho`, `publicar-topologia`, `exemplo-eco`) e os testes. Nenhum serviço recebe essa palavra-passe.

`internal/kafka` escolhe as credenciais por esta ordem:

1. `Utilizador` na `Config` (ferramentas e testes) ou `KAFKA_UTILIZADOR`, que o `compose.yaml` define em cada serviço.
2. O nome do serviço, se o ambiente tiver a palavra-passe dele. É o que faz `make run-c1-aquisicao` funcionar só com o `.env`.
3. Nenhuma: ligação sem autenticação. O broker deste projeto recusa-a.

**Mudar uma palavra-passe:** altera-a no `.env` e corre `docker compose up -d`. O Compose recria o `kafka-init`, que grava a nova, e o serviço.

## Permissões

A tabela está em `scripts/criar_acls.sh` e é a única fonte. `Write` e `Read` já incluem `Describe`.

| Utilizador | Publica | Subscreve | Grupos (prefixo) |
|---|---|---|---|
| `c0-gateway` | comandos-gestor, pedidos-bd | configuracao, estado, previsoes, alocacoes, alertas, indicadores, simulacao-resultados, respostas-gestor, respostas-bd | — |
| `c1-aquisicao` | eventos-validados, anomalias, escalas | configuracao | — |
| `c2-estado-virtual` | estado, anomalias, pedidos-bd | configuracao, eventos-validados, respostas-bd | — |
| `c3-topologia` | configuracao, respostas-gestor, pedidos-bd | comandos-gestor, respostas-bd | `c3-topologia` |
| `c4-alocacao` | alocacoes, comandos-atuacao, respostas-gestor, pedidos-bd | configuracao, estado, escalas, confirmacoes-atuacao, comandos-gestor, respostas-bd | `c4-alocacao` |
| `c5-previsao` | previsoes, pedidos-bd | configuracao, estado, escalas, respostas-bd | — |
| `c6-gestao-indicadores` | indicadores, alertas, respostas-gestor, pedidos-bd | configuracao, estado, eventos-validados, alocacoes, anomalias, previsoes, escalas, comandos-gestor, respostas-bd | `c6-` |
| `c7-simulacao` | simulacao-resultados, respostas-gestor | configuracao, estado, escalas, comandos-gestor | `c7-simulacao` |
| `c8-atuacao` | confirmacoes-atuacao | configuracao, comandos-atuacao | `c8-atuacao` |
| `c9-acesso-dados` | respostas-bd | pedidos-bd | `c9-acesso-dados` |

**Mudar uma permissão:** altera a tabela do script e corre `bash scripts/criar_acls.sh`. O script cria o que falta e retira o que está a mais, incluindo ACL criadas à mão.

## Verificar

```bash
bash scripts/criar_acls.sh --listar                              # ACL em vigor
go test -tags=integracao ./internal/kafka/... -run Acl -v        # recusas e permissões, com os utilizadores reais
make verificar                                                   # Kafka e MySQL a partir do Mac
docker compose exec kafka grep Denied /opt/kafka/logs/kafka-authorizer.log    # tudo o que o broker recusou
```

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| `kafka-init` sai com 1 e os serviços não arrancam | falta uma `KAFKA_SENHA_*` | `docker compose logs kafka-init`; `bash scripts/segredos_kafka.sh`; `docker compose up -d` |
| `SASL_AUTHENTICATION_FAILED` | a palavra-passe do `.env` não é a que está no broker | `docker compose up -d` (volta a gravá-la) |
| `TOPIC_AUTHORIZATION_FAILED` | o serviço usa um tópico que não está na tabela | acrescentá-lo em `scripts/criar_acls.sh`, se fizer sentido |

## Limites

- **Sem TLS.** O SCRAM não envia a palavra-passe em claro, mas as mensagens circulam sem cifra. A documentação do Kafka recomenda TLS com SCRAM. No protótipo, o tráfego não sai da máquina. Num ambiente real, os dois listeners passavam a `SASL_SSL`.
- **O C9 confia em quem lhe escreve.** A ACL decide quem pode publicar em `pedidos-bd`, não que operações cada serviço pode pedir.
- **Quem controla o Docker controla o Kafka**, porque pode entrar no contentor e usar o `INTERBROKER`.

## Fontes

- [Autorização e ACL, Kafka 4.3](https://kafka.apache.org/43/security/authorization-and-acls/)
- [Autenticação com SASL, Kafka 4.3](https://kafka.apache.org/43/security/authentication-using-sasl/)
