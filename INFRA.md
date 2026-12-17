# Infraestrutura do protótipo — Pentágono TwinPark

## Primeira vez
```bash
cp .env.example .env          # e mudar as palavras-passe
echo ".env" >> .gitignore     # o .env nunca vai para o Git
docker compose up -d
docker compose ps             # kafka e mysql-* «healthy»; kafka-init «exited (0)»
docker compose logs kafka-init
go get github.com/twmb/franz-go@latest github.com/twmb/franz-go/pkg/kadm@latest github.com/go-sql-driver/mysql@latest
go run ./cmd/verificar-infra
```

## O que arranca
| Contentor | Porta no Mac | Função |
|---|---|---|
| kafka | 9094 | Kafka 4.3.1, um nó KRaft; tópicos com 2 partições |
| kafka-init | — | cria os 16 tópicos da Tabela 28 e termina |
| mysql-operacional | 3306 | esquemas estado_virtual, topologia, alocacao, previsao, indicadores, leitura; utilizador c9 |
| mysql-simulacao | 3307 | esquema simulacao; utilizador c7 |

Dentro do Docker, os serviços usam `kafka:9092` e `mysql-operacional:3306`.

## Comandos úteis
```bash
bash scripts/kafka.sh topicos                    # tópicos e partições
bash scripts/kafka.sh ler estado                 # mensagens de um tópico
bash scripts/kafka.sh atraso                     # lag dos grupos de consumidores
docker compose exec mysql-operacional mysql -uroot -p    # consola MySQL
docker compose down -v                           # apagar tudo e recomeçar (os scripts SQL voltam a correr)
```

## Estrutura
- `cmd/<serviço>/` — um `main.go` por serviço (C0 a C9, simulador, emulador do gateway)
- `internal/mensagens/` — estruturas Go das mensagens de cada tópico (contrato comum)
- `sql/` — esquemas MySQL (Anexo A.3); só correm quando o volume é criado
- `scripts/` — criação de tópicos e atalhos do Kafka
- `web/` — HTML, CSS e JS do Gestor, servidos pelo C0
- `Dockerfile` — imagem de qualquer serviço: `docker build --build-arg SERVICO=c1-aquisicao .`

## Serviços (perfis do Compose)
O `compose.yaml` tem uma entrada por serviço Go, todas com o mesmo Dockerfile (`SERVICO` = pasta em `cmd/`).

- Perfil `servicos`: os dez serviços de produção (`c0-gateway` a `c9-acesso-dados`). **Ficam fora do `up -d` simples** enquanto não existirem, porque a construção falharia.
- Perfil `teste`: `simulador` e `emulador-gateway`.

Quando um serviço fica pronto (a sua tarefa termina), retira-se o perfil `servicos` da entrada dele em `compose.yaml`. Por exemplo, para o C1, `profiles: [servicos]` passa a não existir, e `docker compose up -d` passa a incluí-lo.

```bash
docker compose --profile servicos up -d --build      # todos os serviços de produção
docker compose --profile teste up -d --build         # simulador e emulador
docker compose --profile servicos config --services  # lista os dez serviços
```

Variáveis de ambiente de segredos (`GESTOR_PALAVRA_PASSE`, `SEGREDO_PSEUDONIMIZACAO`, `C7_DB_PASSWORD`, `C9_DB_PASSWORD`) vêm do `.env`. Nunca vão para o `compose.yaml`.

