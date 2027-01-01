# Atalhos do Pentágono TwinPark. Lista os alvos com: make help

.PHONY: help up up-teste down reset ps verificar fmt lint test test-integracao topicos
.DEFAULT_GOAL := help

help: ## Lista os alvos disponíveis
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_%-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

up: ## Arranca a infraestrutura (Kafka e MySQL)
	@bash scripts/segredos_kafka.sh
	docker compose up -d

up-teste: ## Arranca a infraestrutura e os serviços do perfil teste, com build
	@bash scripts/segredos_kafka.sh
	docker compose --profile teste up -d --build

down: ## Para os contentores (mantém os dados)
	docker compose down

reset: ## Apaga volumes e recria tudo (os scripts SQL voltam a correr)
	@bash scripts/segredos_kafka.sh
	docker compose down -v && docker compose up -d

ps: ## Estado dos contentores
	docker compose ps

verificar: ## Verifica a infraestrutura (Kafka e MySQL)
	go run ./cmd/verificar-infra

fmt: ## Formata o código com gofmt
	gofmt -w .

lint: ## Verifica formatação (gofmt) e go vet
	test -z "$$(gofmt -l .)" && go vet ./...

test: ## Corre os testes com detetor de corridas
	go test -race ./...

test-integracao: ## Testes de integração ponta a ponta (APAGA os volumes do Compose; ver scripts/test_integracao.sh)
	@if [ -f scripts/test_integracao.sh ]; then bash scripts/test_integracao.sh; else echo "scripts/test_integracao.sh ainda não existe (T36)"; fi

topicos: ## Lista os tópicos Kafka e as partições
	bash scripts/kafka.sh topicos

run-%: ## Corre um serviço, ex.: make run-c1-aquisicao
	go run ./cmd/$*

logs-%: ## Segue os logs de um contentor, ex.: make logs-kafka
	docker compose logs -f $*
