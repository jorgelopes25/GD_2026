# T23 — C0: autenticação, autorização e sessões

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T22, T17 (operações `leitura.*`) | C0 | RNF04 |

## Objetivo
As funções de gestão exigem autenticação e autorização, as sessões inativas expiram e cada alteração fica registada com o utilizador.

## Ficheiros
```
cmd/c0-gateway/autenticacao.go (+ _test)
cmd/c0-gateway/sessoes.go (+ _test)
cmd/c0-gateway/auditoria.go
cmd/c0-gateway/tls.go             (MVP+)
```
Dependência nova autorizada: `golang.org/x/crypto/bcrypt`.

## Especificação

### Utilizadores
- No arranque: se `leitura.contar_utilizadores == 0`, cria o utilizador `GESTOR_UTILIZADOR` com `GESTOR_PALAVRA_PASSE` (bcrypt, custo 12) e papel `GESTOR`. Se a palavra-passe estiver vazia ou for `mudar-isto`, **recusa arrancar** com uma mensagem clara.
- Papéis: `GESTOR` (lê e escreve), `CONSULTA` (só lê).

### Login — `POST /api/sessao`
- Corpo `{"utilizador","palavra_passe"}`. Compara com `bcrypt.CompareHashAndPassword`; utilizador inexistente → compara com um hash fixo na mesma (tempo constante). Falha → `401` com mensagem genérica "credenciais inválidas".
- Limite: 5 tentativas falhadas por utilizador e por IP em 15 min → `429`.
- Sucesso: token = 32 bytes de `crypto/rand` em base64url; guarda `SHA-256(token)` com `leitura.criar_sessao`, `expira_em = agora + SESSAO_INATIVIDADE` (15m). Cookie:
  `tp_sessao=<token>; Path=/; HttpOnly; SameSite=Strict; Secure` (sem `Secure` se `TLS` estiver desligado e o pedido vier de `localhost`, para o desenvolvimento funcionar). Resposta `{"utilizador","papel"}`.

### Middleware
- Rotas marcadas "sim"/"GESTOR" na T22: lê o cookie → `leitura.tocar_sessao` (renova `expira_em`) → põe `utilizador` e `papel` no contexto. Sem cookie ou sessão inválida/expirada → `401`.
- Cache local da sessão durante 10 s para não ir ao C9 em cada pedido (a expiração continua a ser verificada com a hora local).
- Escritas (POST/PUT/DELETE) exigem `GESTOR` → senão `403`.
- Proteção CSRF: escritas exigem o cabeçalho `X-Requested-With: twinpark` (o JavaScript da T25 envia-o); sem ele → `403`.
- `DELETE /api/sessao` → `leitura.terminar_sessao` e apaga o cookie. `GET /api/eu` → utilizador e papel.

### Auditoria
Antes de enviar qualquer comando: `leitura.registar_auditoria` (correlação, utilizador, comando, parâmetros **sem palavras-passe**); depois da resposta: `leitura.concluir_auditoria`. O `utilizador` vai também dentro do `ComandoGestor` para os serviços registarem `decidido_por`.

### HTTPS (MVP+)
`TLS=true` → se não existirem `TLS_CERT`/`TLS_CHAVE`, gera um certificado autoassinado ECDSA para `localhost` no arranque (em memória) com `crypto/x509`, e serve HTTPS.

## Testes
Login certo/errado; 6.ª tentativa → 429; sem cookie → 401; papel CONSULTA numa escrita → 403; sessão expira com `relogio.Falso` após 15 min sem pedidos e não expira se houver pedidos; escrita sem `X-Requested-With` → 403; auditoria chamada com o utilizador certo; a palavra-passe nunca aparece em logs (teste que captura o log).

## Verificação
```bash
go test ./cmd/c0-gateway/... -run 'Auten|Sess|Audit' -v
curl -si localhost:8080/api/estado | head -1                                            # 401
curl -si -c /tmp/c -X POST localhost:8080/api/sessao -d '{"utilizador":"gestor","palavra_passe":"<a do .env>"}' | head -1   # 200
curl -si -b /tmp/c localhost:8080/api/estado | head -1                                  # 200
```
