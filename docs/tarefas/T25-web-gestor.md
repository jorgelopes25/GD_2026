# T25 — Aplicação web do Gestor (HTML, CSS, JavaScript)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | G | T22, T23, T24 (as páginas de alocações, alertas, previsões e simulação ficam vazias até T27, T32, T30, T35) | C0 (O2.4.1.i, O1.3.i, O3.1.3.i, O3.2.1.i, O3.3.1.i, O4.1.1.i, O4.2.2.i, O2.1.2.i) | RNF07 |

## Objetivo
Uma aplicação de página única, sem framework nem compilação, servida pelo C0, que permite fazer **todo o cenário de demonstração sem consola**.

## Ficheiros
```
web/index.html            estrutura, navegação por abas (#mapa, #alocacoes, #alertas, #indicadores, #topologia, #anomalias, #simulacao)
web/condutor.html         página do condutor
web/css/estilo.css
web/js/api.js             fetch com credenciais, X-Requested-With, tratamento de 401 → login
web/js/stream.js          EventSource('/api/stream') com reconexão
web/js/estado.js          armazenamento em memória das projeções + subscrições
web/js/mapa.js, alocacoes.js, alertas.js, indicadores.js, topologia.js, anomalias.js, simulacao.js, login.js
web/embed.go              atualizar o //go:embed
```
Módulos ES (`<script type="module">`). Sem bibliotecas externas nem CDN (a CSP só permite `'self'`). Gráficos em SVG desenhado à mão.

## Especificação

### Geral
- Ecrã de login se `GET /api/eu` der 401. Cabeçalho com utilizador, papel, botão "Sair" e um indicador da ligação SSE (ligado/a religar).
- Português de Portugal em toda a interface. Datas na hora local do browser, `HH:MM:SS`.
- Acessível: contraste AA, foco visível, botões com texto, `aria-live="polite"` na zona de alertas novos.
- Utilizador `CONSULTA`: botões de escrita escondidos.

### Mapa (`#mapa`) — RNF07: estados claramente distintos
- Grelha por zona (NORTE, SUL, PARQUE, acessos) com um mosaico por espaço: ID, estado, serviço atribuído (se houver).
- Codificação **com cor e com forma/ícone/texto** (nunca só cor):

| Estado | Cor | Sinal adicional |
|---|---|---|
| LIVRE | verde | contorno simples, texto "Livre" |
| OCUPADO | vermelho | preenchido, texto "Ocupado" |
| ATRIBUÍDO (livre com atribuição ATIVA) | azul | texto com o `servico_id` |
| DESCONHECIDO | cinzento | texto "?" |
| DESATUALIZADO / INDISPONÍVEL | padrão tracejado por cima do estado | ícone de relógio, texto "sem dados há N s" |
| FECHADO / MANUTENÇÃO | cinzento escuro riscado | texto |
| em conflito (alerta ativo) | contorno laranja grosso | ícone ⚠ |

- Barra no topo: ocupação do parque `ocupados/capacidade` e taxa de ocupação dos cais.
- Atualiza em tempo real pelo SSE; clicar num mosaico abre o detalhe (último evento, sincronização, atribuições).

### Alocações (`#alocacoes`)
Tabela das atribuições ativas e em curso; secção destacada **"Propostas de realocação"** com serviço, cais original, cais proposto, motivo e botões **Confirmar** / **Rejeitar** (`POST /api/alocacoes/{id}/confirmar|rejeitar`). Mostra o erro do servidor se houver `409`.

### Alertas (`#alertas`)
Lista por severidade e hora; badge no menu com o número de alertas ATIVOS; botão "Reconhecer". Severidades com cor **e** ícone/texto.

### Indicadores (`#indicadores`)
Cartões com os indicadores principais (valor, unidade, variação face ao período anterior com seta ▲▼) e um gráfico SVG de linha da previsão de ocupação (15/30/60 min) com a linha do limiar de saturação.

### Topologia (`#topologia`)
Tabela de espaços com edição em formulário (estado operacional, comprimento, tipos de viatura); envia `versao_esperada`; trata `409` com "a configuração mudou, recarregue". Criar espaço e fonte.

### Anomalias (`#anomalias`)
Tabela filtrável por fonte e período (`GET /api/anomalias`).

### Simulação (`#simulacao`) — preparada para a T35
Formulário de cenário (nome, semente, multiplicador de chegadas, cais fechados), lista de cenários e comparação de resultados em tabela.

### Condutor (`condutor.html?servico=S011`)
Página grande, legível ao longe: "Serviço S011 → **CAIS04**", hora prevista; atualiza a cada 10 s com `GET /api/condutor/{id}`. É a atuação **digital** (O2.1.2.i).

## Verificação
- Com o cenário demo a correr: login, ver o mapa a mudar, ver o alerta de conflito, confirmar a realocação, ver o condutor de S011 passar para CAIS04.
- Testa em Chrome e Safari. Sem erros na consola (abre as ferramentas do programador).
- Se tiveres o browser disponível como ferramenta, grava capturas de ecrã de cada aba e anexa-as ao relatório (`docs/capturas/`).
- `go test ./cmd/c0-gateway/...` continua a passar (o embed compila).
