# T38 — Segurança do Kafka: SASL/SCRAM e ACL por componente

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| Pós | M | MVP concluído (T36 a passar) | infraestrutura, `internal/kafka` | RNF04, RNF10, RNF12 |

## Objetivo
Cada serviço autentica-se no Kafka com o seu utilizador e só pode publicar e ler os tópicos da tabela da secção 4 do contexto. Isto torna o RNF10 (o C7 não consegue escrever em tópicos de operação) e o RNF12 (só o C4 publica comandos de atuação; só o C8 os lê) verificáveis na própria infraestrutura.

## Antes de começar
Confirma na documentação oficial do Apache Kafka **4.3** (KRaft) a forma atual de configurar SCRAM e o `StandardAuthorizer`; os nomes das propriedades abaixo são os esperados, mas verifica-os antes de aplicar. Se algo não bater certo, para e reporta com a ligação para a documentação.

## Ficheiros
```
compose.yaml                     listeners e variáveis do Kafka
scripts/criar_utilizadores_kafka.sh
scripts/criar_acls.sh
internal/kafka/cliente.go        opção SASL
.env.example                     KAFKA_SENHA_<SERVICO> para cada serviço
docs/seguranca_kafka.md
```

## Especificação
- Listeners: `CONTROLLER` (PLAINTEXT, interno), `INTERBROKER` (PLAINTEXT, só dentro do contentor), `INTERNA` (SASL_PLAINTEXT, rede Docker, porta 9092), `EXTERNA` (SASL_PLAINTEXT, 9094).
- `KAFKA_SASL_ENABLED_MECHANISMS=SCRAM-SHA-512`, `KAFKA_AUTHORIZER_CLASS_NAME=org.apache.kafka.metadata.authorizer.StandardAuthorizer`, `KAFKA_SUPER_USERS=User:admin`, `KAFKA_ALLOW_EVERYONE_IF_NO_ACL_FOUND=false`.
- `criar_utilizadores_kafka.sh` (corre no `kafka-init`): `kafka-configs.sh --alter --add-config 'SCRAM-SHA-512=[password=...]' --entity-type users --entity-name <servico>` para `admin` e cada serviço.
- `criar_acls.sh`: a partir de uma tabela no próprio script (copiada da secção 4 do contexto), `kafka-acls.sh --add --allow-principal User:<s> --operation Write --topic <t>` para quem publica, `Read` para quem subscreve, `Read` nos grupos (`--group <prefixo> --resource-pattern-type prefixed`) e `Describe` onde for preciso. Pedido/resposta: todos os serviços que usam o C9 escrevem em `pedidos-bd` e leem `respostas-bd`.
- `internal/kafka`: se `KAFKA_UTILIZADOR` estiver definido, usa `kgo.SASL(scram.Auth{User, Pass}.AsSha512Mechanism())`.

## Testes (`//go:build integracao`)
- C7 (utilizador `c7-simulacao`) a publicar em `estado` → erro de autorização.
- `c1-aquisicao` a publicar em `comandos-atuacao` → erro.
- `c8-atuacao` a ler `comandos-atuacao` → permitido.
- `make test-integracao` continua a passar.

## Verificação
```bash
bash scripts/criar_acls.sh --listar
go test -tags=integracao ./internal/kafka/... -run Acl -v
make test-integracao
```
