# Pentágono TwinPark

Gémeo digital do Centro Coordenador de Transportes de Braga (terminal de autocarros). Sensores de vaga, cancelas e GPS produzem eventos; o gémeo valida-os, mantém o estado virtual de cada cais e lugar, atribui cais às chegadas previstas na escala horária, prevê a lotação, calcula indicadores, emite alertas e corre simulações isoladas. O Gestor usa uma aplicação web.

A arquitetura é orientada a eventos (Kafka), com CQRS e event sourcing leve, e um serviço Go por componente, tudo em Docker Compose com MySQL para persistência.

> **Dados fictícios.** O protótipo usa dados de teste. Nenhum dado apresentado é real do CCTB.

## Arranque rápido

```bash
cp .env.example .env     # e mudar as palavras-passe
make up                  # arranca Kafka e MySQL
make verificar           # confirma que a infraestrutura responde
make help                # lista os restantes atalhos
```

Detalhes da infraestrutura, portas e comandos: [INFRA.md](INFRA.md).

## Demonstração

```bash
bash scripts/demo.sh                              # prepara tudo; apaga os dados anteriores
docker compose --profile teste up -d --no-deps simulador    # minuto 0
```

A aplicação fica em `http://localhost:8080`. O guião de 15 minutos, com o que fazer, dizer e ver em cada passo, está em [docs/demo.md](docs/demo.md).

## Componentes

| Pasta | Componente | Responsabilidade |
|---|---|---|
| `c0-gateway` | C0 Gateway e aplicação do Gestor | HTTP, autenticação, sessões, web, projeções de leitura, SSE |
| `c1-aquisicao` | C1 Aquisição | receção UDP/HTTP, validação, deduplicação, ordenação, publicação; adaptador de escalas |
| `c2-estado-virtual` | C2 Estado Virtual | aplica eventos ao estado, sincronização das fontes |
| `c3-topologia` | C3 Topologia | cais, lugares, sensores, cancelas, atuadores; validador |
| `c4-alocacao` | C4 Alocação | atribuição, conflitos, realocação, libertação, comandos de sinalização |
| `c5-previsao` | C5 Previsão | previsão de lotação |
| `c6-gestao-indicadores` | C6 Gestão de Indicadores | indicadores, anomalias, regras de alerta, alertas, exportação |
| `c7-simulacao` | C7 Simulação | cenários isolados e reproduzíveis |
| `c8-atuacao` | C8 Atuação | envia comandos só a painéis de sinalização (emulados) |
| `c9-acesso-dados` | C9 Acesso a Dados | único componente com credenciais da base operacional |
| `simulador` | Simulador de eventos | gera eventos físicos e serve a escala horária (teste) |
| `emulador-gateway` | Emulador do gateway de sinalização | simula os painéis que o C8 comanda (teste) |

## Documentação

- [INFRA.md](INFRA.md) — infraestrutura do protótipo, portas e comandos úteis.
- [docs/demo.md](docs/demo.md) — guião da demonstração e o que fazer se algo correr mal.
- [docs/TAREFAS_MVP.md](docs/TAREFAS_MVP.md) — definição do MVP, marcos e divisão de tarefas.
- [docs/tarefas/00-CONTEXTO-AGENTE.md](docs/tarefas/00-CONTEXTO-AGENTE.md) — convenções, contratos e regras comuns às tarefas.
- [docs/decisoes.md](docs/decisoes.md) — divergências entre o relatório M2 e o repositório, à espera de decisão da equipa.

## Desenvolvimento

```bash
make fmt          # formata
make lint         # gofmt e go vet
make test         # testes com detetor de corridas
make run-c1-aquisicao
```
