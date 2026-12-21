# T39 — Guião de demonstração e documentação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | P | T36 (o cenário demo funciona) | documentação | RNF07 |

## Objetivo
Qualquer pessoa da equipa (ou de fora) consegue fazer a demonstração em 15 minutos seguindo só um documento.

## Ficheiros
```
docs/demo.md
README.md           secção "Demonstração"
INFRA.md            atualizado com todos os serviços
scripts/demo.sh     prepara o ambiente
```

## Especificação

### `scripts/demo.sh`
`make reset`; `docker compose --profile servicos up -d --build`; espera por todos *healthy*; imprime o URL (`http://localhost:8080`), o utilizador e onde está a palavra-passe; **não** arranca o simulador (é o primeiro passo da demonstração).

### `docs/demo.md`
Para cada passo da secção 10 do contexto: o que fazer (comando ou clique), o que dizer em uma frase (ligação ao DIKW e ao RNF correspondente) e o que deve aparecer no ecrã. Estrutura:
1. Preparação (antes da apresentação): `bash scripts/demo.sh`, abrir 3 separadores (mapa, alertas, `condutor.html?servico=S011`, e o emulador se o C8 existir).
2. Arranque do mundo físico: `docker compose --profile teste up -d simulador` (minuto 0).
3. Passos 2–8 com os minutos aproximados em que acontecem.
4. Passo 8 (recuperação): `docker compose stop c2-estado-virtual`, esperar 30 s, `start`.
5. "Se algo correr mal": tabela sintoma → causa provável → comando para ver (`make logs-<serviço>`, `bash scripts/kafka.sh atraso`).
6. Plano B: ligação para o vídeo gravado.

Inclui capturas de ecrã (em `docs/capturas/`) dos momentos-chave, se o agente tiver um browser disponível; senão, deixa marcadores `![passo 4](capturas/passo4.png)` e uma lista das capturas a tirar.

## Verificação
Corre o guião do princípio ao fim e marca cada passo como verificado no relatório. Se um passo falhar, regista-o como problema (com a tarefa responsável) em vez de alterar o guião para o esconder.
