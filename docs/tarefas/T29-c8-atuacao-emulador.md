# T29 — C8 Atuação e emulador do gateway de sinalização

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP+ | M | T28; D2 com C8 mantido | C8, emulador-gateway | RNF12 |

## Objetivo
O C8 é o **único** componente que fala com "equipamento", e só com painéis de sinalização. Recusa qualquer comando que não seja para um atuador `SINALIZACAO` registado e ativo. O emulador faz de gateway físico dos painéis.

## Ficheiros
```
cmd/c8-atuacao/main.go
cmd/c8-atuacao/guarda.go (+ _test)       verificação RNF12
cmd/c8-atuacao/envio.go (+ _test)
cmd/emulador-gateway/main.go (+ _test)
cmd/emulador-gateway/pagina.go           HTML simples
```

## Especificação

### C8
- Segue `configuracao` (`CarregarAteAoFim` + contínuo) e mantém os atuadores em memória.
- Consome `comandos-atuacao` (grupo `c8-atuacao`). Por cada comando:
  1. **Guarda RNF12** (função pura `Permitido(cmd, atuadores) (bool, motivo)`): o `atuador_id` existe, `tipo == "SINALIZACAO"`, `ativo == true`, `estado_desejado` válido. Caso contrário → confirmação `RECUSADO` com o motivo, log `WARN`, contador `recusados`, e **nenhum envio**.
  2. Ignora versões ≤ à última aplicada a esse atuador (memória).
  3. Se `emitido_em + validade_s < agora` → `EXPIRADO`.
  4. `POST {URL_EMULADOR}/paineis/{atuador_id}` com `{"comando_id","estado","texto","versao"}`, timeout 2 s, até 3 tentativas com 500 ms.
  5. Publica `ConfirmacaoAtuacao` em `confirmacoes-atuacao` (`CONFIRMADO` com `estado_lido` e `latencia_ms`, ou `FALHADO` com `erro`).
- O URL do emulador vem só da configuração; o C8 não aceita endereços vindos das mensagens.

### Emulador
- `PORTA_HTTP` (8095), `FALHA_PCT` (5), `ATRASO_MS` (200), semente fixa `SEMENTE` (1).
- `POST /paineis/{id}` → espera `ATRASO_MS ± 50%`; com probabilidade `FALHA_PCT` responde `503`; senão guarda e responde `200 {"estado_lido": <estado>}`.
- `GET /` → página HTML com uma tabela dos painéis (ID, estado, texto, versão, hora), com cor por estado e `<meta http-equiv="refresh" content="2">`.
- `GET /paineis` → JSON.

### Notas da implementação (2026-12-29)
- **Versão igual à aplicada:** em vez de a ignorar, o C8 volta a publicar a confirmação dessa versão, sem reenviar ao painel. O C4 republica um comando quando não viu a confirmação (T28); assim o comando fica CONFIRMADO em vez de expirar e ser pedido de novo. Versões menores continuam ignoradas.
- **Atuadores não SINALIZACAO:** `ElementoConfiguracao.Atuador()` já os recusa, por isso nunca entram na memória do C8 e a guarda trata-os como desconhecidos.
- **URL:** o id do atuador entra no caminho com `url.PathEscape`, e só depois de a guarda o aceitar; o anfitrião vem só de `URL_EMULADOR`.
- **Página do emulador:** CSP `default-src 'none'; style-src 'unsafe-inline'` (só HTML e um `<style>`, sem scripts).

## Testes
Guarda: `CANCELA-N` → recusado; atuador inativo → recusado; `SINAL-CAIS03` → permitido. Envio contra o emulador em `httptest`: sucesso, 503 e nova tentativa, timeout.

## Verificação
```bash
go test ./cmd/c8-atuacao/... ./cmd/emulador-gateway/...
# integrado: publicar à mão um comando para CANCELA-N
# → confirmacoes-atuacao com RECUSADO e nada no emulador
open http://localhost:8095/     # painéis a mudar durante o cenário demo
```
No fim, retira o perfil `servicos` do `c8-atuacao`.
