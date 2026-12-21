# T33 — C6: serviço base e registo de anomalias

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T12, T16, T17 (padrão), T22 (`internal/gestor`) | C6 | RNF02 |

## Objetivo
Criar o serviço `c6-gestao-indicadores` (a estrutura que T31, T32 e T34 completam) e persistir cada anomalia publicada pelo C1 e pelo C2, consultável por fonte e período (rastreabilidade de anomalias, Tabela 16).

## Ficheiros
```
cmd/c6-gestao-indicadores/main.go
cmd/c6-gestao-indicadores/anomalias.go (+ _test)
cmd/c9-acesso-dados/operacoes_indicadores.go      gravar_anomalia, listar_anomalias
```

## Especificação
- `main.go`: arranca as partes como *goroutines* independentes (anomalias, indicadores, alertas, comandos, exportação); cada parte nova é acrescentada pela sua tarefa. Uma parte que falhe termina o serviço (o Compose reinicia-o).
- Consumidor de `anomalias` com **grupo** `c6-anomalias` (precisa de ver todas exatamente uma vez a nível lógico).
- Cada anomalia → `indicadores.gravar_anomalia{anomalia_uid: anomalia_id, evento_id, fonte_id, espaco_id, origem, payload_original, motivo, detetado_em}`. `DUPLICADO` → ignora (reentrega). `motivo` na BD = `<MOTIVO>: <detalhe>` limitado a 255 caracteres.
- Comando `indicadores.listar_anomalias{fonte_id?, motivo?, desde?, ate?, limite (≤ 500, omissão 100)}` → `indicadores.listar_anomalias` no C9 (ordenado por `detetado_em DESC`).

## Testes
Reentrega da mesma anomalia não cria duas linhas; filtros da listagem (integração contra MySQL).

## Verificação
```bash
go test ./cmd/c6-gestao-indicadores/...
# integrado: enviar um evento de sensor desconhecido ao C1
docker compose exec mysql-operacional sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "SELECT origem, fonte_id, motivo FROM indicadores.anomalia_evento ORDER BY detetado_em DESC LIMIT 5"'
```
No fim, retira o perfil `servicos` do `c6-gestao-indicadores`.
