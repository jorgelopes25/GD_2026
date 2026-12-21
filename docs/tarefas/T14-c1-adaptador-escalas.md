# T14 — C1: adaptador de escalas horárias

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T09, T11 | C1 (acrescentado no passo 5 do CRAFT) | RNF03, RNF08 |

## Objetivo
Consultar periodicamente o Sistema de Escalas Horárias, normalizar e publicar no tópico `escalas` as alterações. O C1 é a porta única de entrada de dados externos.

## Ficheiros
- `cmd/c1-aquisicao/escalas.go` (+ `escalas_test.go`)

## Especificação
- Configuração: `URL_ESCALAS` (`http://localhost:8090/escalas`), `PERIODO_ESCALAS` (30s), `JANELA_ESCALAS` (24h), `TIMEOUT_ESCALAS` (5s).
- A cada período: `GET {URL_ESCALAS}?desde=<agora-1h>&ate=<agora+JANELA>` com timeout.
- Converte cada serviço em `mensagens.Escala` (com `recebida_em = agora`), valida (`Validar()`), e **só publica** os serviços novos ou alterados desde a última publicação (compara um *hash* dos campos, guardado em memória por `servico_id`). Chave: `servico_id`.
- Serviço inválido → anomalia `VALOR_INVALIDO` com `origem: "c1-aquisicao"`, `fonte_id: "ESCALAS"`.
- Falha (erro de rede, timeout, status ≠ 200):
  - mantém a última escala conhecida (não publica nada);
  - à **primeira** falha de uma sequência publica a anomalia `FONTE_INDISPONIVEL` com `fonte_id: "ESCALAS"`; enquanto continuar a falhar não repete; quando recuperar, regista `INFO` e publica tudo outra vez (força republicação completa).
- Contadores: `escalas_publicadas`, `escalas_falhas`.
- Arranque: a primeira consulta é imediata; o C1 fica pronto mesmo que o sistema de escalas esteja em baixo (RNF03).

## Testes
Com `httptest.Server`:
- primeira consulta publica tudo; a segunda, sem alterações, não publica nada; alterar uma partida publica só esse serviço;
- 503 → uma anomalia `FONTE_INDISPONIVEL`; três 503 seguidos → continua uma; recupera → republica tudo.

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -run Escalas -v
# integrado: simulador + C1
curl -s -X POST 'localhost:8090/controlo/escalas?disponivel=false'
bash scripts/kafka.sh ler anomalias | grep FONTE_INDISPONIVEL
```
