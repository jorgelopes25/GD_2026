# Contratos das mensagens — Pentágono TwinPark

Este documento descreve as mensagens Kafka trocadas entre os componentes. A fonte de verdade é o pacote `internal/mensagens`; os exemplos são os ficheiros de `internal/mensagens/testdata/`, que os testes validam.

**Este documento substitui a Tabela 28 do relatório M2.** As diferenças estão em `docs/decisoes.md`, decisão D3.

## 1. Tópicos

Todos os tópicos têm 2 partições. Mensagens sempre dentro do envelope (secção 2).

| Tópico | Retenção / compactação | Publica | Subscreve | Chave | Tipo da mensagem |
|---|---|---|---|---|---|
| `eventos-validados` | retenção infinita | C1 | C2, C6 | `espaco_id` | `evento_validado` |
| `anomalias` |  | C1, C2 | C6 | `fonte_id` (ou `espaco_id`) | `anomalia` |
| `escalas` |  | C1 | C4, C5, C6, C7 | `servico_id` | `escala` |
| `configuracao` | compactado | C3 | C0, C1, C2, C4, C5, C6, C7, C8 | `TIPO:id`, ex.: `ESPACO:CAIS03` | `elemento_configuracao` |
| `estado` |  | C2 | C0, C4, C5, C6, C7 | `espaco_id`, ou `PARQUE:<parque_id>` | `estado_espaco`, `estado_parque` |
| `previsoes` |  | C5 | C0, C6 | `TIPO:<tipo_espaco>` | `previsao` |
| `alocacoes` |  | C4 | C0, C6 | `espaco_id` | `evento_alocacao` |
| `alertas` |  | C6 | C0 | `alerta_id` | `alerta` |
| `indicadores` |  | C6 | C0 | `<nome>\|<ambito>` | `indicador` |
| `comandos-gestor` |  | C0 | C3, C4, C6, C7 | `correlacao_id` | `comando_gestor` |
| `respostas-gestor` |  | C3, C4, C6, C7 | C0 | `<origem>/<instancia>` | `resposta_gestor` |
| `pedidos-bd` |  | C0, C2–C6 | C9 | chave de ordenação ou `pedido_id` | `pedido_bd` |
| `respostas-bd` |  | C9 | quem pediu | `<origem>/<instancia>` | `resposta_bd` |
| `comandos-atuacao` | compactado | C4 | C8 | `atuador_id` | `comando_atuacao` |
| `confirmacoes-atuacao` |  | C8 | C4 | `atuador_id` | `confirmacao_atuacao` |
| `simulacao-resultados` |  | C7 | C0 | `cenario_id` | `resultado_simulacao` |

Encaminhamento de `comandos-gestor` pelo prefixo do nome do comando: `topologia.*` → C3, `alocacao.*` → C4, `indicadores.*`, `regras.*`, `alertas.*`, `exportacao.*` → C6, `simulacao.*` → C7. Cada componente consome com o seu grupo e ignora (com *commit*) os comandos que não lhe pertencem.

## 2. Envelope

Todas as mensagens são JSON com este envelope (`internal/mensagens/envelope.go`):

```json
{
  "mensagem_id": "01JF000000000000000000000B",
  "tipo": "evento_validado",
  "versao_esquema": 1,
  "origem": "c1-aquisicao",
  "instancia": "c1-aquisicao-7f9c",
  "correlacao_id": "",
  "criado_em": "2026-12-17T10:30:00.123Z",
  "payload": {
    "evento_id": "EV-000123",
    "fonte_id": "SENSOR-CAIS01",
    "espaco_id": "CAIS01",
    "viatura_id": "VIA-0042",
    "tipo_evento": "OCUPACAO",
    "estado": "OCUPADO",
    "timestamp": "2026-12-17T10:30:00.123Z",
    "recebido_em": "2026-12-17T10:30:00.150Z",
    "validado_em": "2026-12-17T10:30:00.160Z"
  }
}
```

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `mensagem_id` | string (ULID, 26 caracteres) | sim | único; ordenável no tempo |
| `tipo` | string | sim | valor da coluna `tipo` da tabela de tópicos |
| `versao_esquema` | inteiro | sim | só `1` é aceite por `Desembrulhar` |
| `origem` | string | sim | componente que publica (ex.: `c1-aquisicao`) |
| `instancia` | string | sim | hostname do contentor |
| `correlacao_id` | string | não | preenchido em pedidos, respostas e comandos |
| `criado_em` | RFC 3339 (UTC) | sim | em UTC, ao milissegundo |
| `payload` | objeto JSON | sim | o contrato do tipo indicado |

**Instantes.** São RFC 3339 em UTC, com precisão de milissegundos. O Go omite zeros finais na fração (um instante às `.100` sai como `.1Z`, e às `.000` sai sem fração). Os leitores têm de aceitar entre 0 e 9 casas decimais.

**Identificadores.** `NovoID` gera ULIDs de 26 caracteres, sem dependências externas.

**Versão.** `Desembrulhar` aceita só `versao_esquema` = 1 e o tipo esperado.

## 3. Chaves de partição

| Função | Exemplo | Uso |
|---|---|---|
| `ChaveConfiguracao(tipo, id)` | `ESPACO:CAIS03` | tópico `configuracao` |
| `ChaveParque(id)` | `PARQUE:CCTB` | tópico `estado` |
| `ChaveResposta(origem, instancia)` | `c0-gateway/abc` | `respostas-*` |
| `ChaveIndicador(nome, ambito)` | `taxa_ocupacao\|CAIS03` | tópico `indicadores` |

## 4. Mensagens

Cada secção mostra os campos JSON exatos e um exemplo válido. Os enums são `type X string` com método `Valido()`.

Erros de validação (`ErroValidacao`) trazem `Motivo` (`CAMPO_EM_FALTA` ou `VALOR_INVALIDO`) e `Campo`. As regras de tempo não ficam no pacote: são do C1.

### 4.1 EventoFisico

- Tópico: — (entrada do C1 a partir das fontes, Tabela 5 do relatório)
- Tipo do envelope: —
- Exemplo: `testdata/evento_valido.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `evento_id` | string | sim | identificador único do evento |
| `fonte_id` | string | sim | identificador do dispositivo |
| `espaco_id` | string | sim | cais, lugar ou acesso |
| `viatura_id` | string | null | não | identificador da viatura, quando disponível |
| `tipo_evento` | enum `TipoEvento` | sim | ENTRADA, SAIDA, OCUPACAO, LIBERTACAO |
| `estado` | enum `EstadoEspaco` | não | se vier: OCUPACAO exige OCUPADO, LIBERTACAO exige LIVRE, ENTRADA e SAIDA não o aceitam |
| `timestamp` | RFC 3339 (UTC) | sim | instante do evento; as regras de tempo são do C1 |

```json
{
  "evento_id": "EV-000123",
  "fonte_id": "SENSOR-CAIS01",
  "espaco_id": "CAIS01",
  "viatura_id": "VIA-0042",
  "tipo_evento": "OCUPACAO",
  "estado": "OCUPADO",
  "timestamp": "2026-12-17T10:30:00.123Z"
}
```

### 4.2 EventoValidado

- Tópico: `eventos-validados` (retenção infinita)
- Tipo do envelope: `evento_validado`
- Exemplo: `testdata/evento_validado.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| (campos de EventoFisico) | — | — | embebidos no mesmo nível |
| `recebido_em` | RFC 3339 (UTC) | sim | instante de receção atribuído pelo C1 |
| `validado_em` | RFC 3339 (UTC) | sim | instante de validação |

```json
{
  "evento_id": "EV-000123",
  "fonte_id": "SENSOR-CAIS01",
  "espaco_id": "CAIS01",
  "viatura_id": "VIA-0042",
  "tipo_evento": "OCUPACAO",
  "estado": "OCUPADO",
  "timestamp": "2026-12-17T10:30:00.123Z",
  "recebido_em": "2026-12-17T10:30:00.150Z",
  "validado_em": "2026-12-17T10:30:00.160Z"
}
```

### 4.3 Anomalia

- Tópico: `anomalias`
- Tipo do envelope: `anomalia`
- Exemplo: `testdata/anomalia.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `anomalia_id` | string | sim | identificador da anomalia |
| `motivo` | enum `MotivoAnomalia` | sim | um dos 14 motivos da especificação |
| `detalhe` | string | não | texto livre |
| `origem` | string | sim | componente que detetou (ex.: c1-aquisicao) |
| `evento_id` | string | null | não | preenchido quando a anomalia é de um evento |
| `fonte_id` | string | null | não |  |
| `espaco_id` | string | null | não |  |
| `payload_original` | JSON | não | se vier, tem de ser JSON válido; JSON inválido guarda-se como string JSON |
| `detetado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "anomalia_id": "AN-000001",
  "motivo": "DUPLICADO",
  "detalhe": "evento_id já processado",
  "origem": "c1-aquisicao",
  "evento_id": "EV-000123",
  "fonte_id": "SENSOR-CAIS01",
  "espaco_id": "CAIS01",
  "payload_original": {
    "evento_id": "EV-000123"
  },
  "detetado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.4 Escala

- Tópico: `escalas`
- Tipo do envelope: `escala`
- Exemplo: `testdata/escala.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `servico_id` | string | sim |  |
| `viatura_id` | string | null | não |  |
| `tipo_viatura` | enum `TipoViatura` | sim | MINI, URBANO, INTERURBANO, ARTICULADO, TURISMO |
| `comprimento_m` | número > 0 | sim | metros |
| `espaco_preferido` | string | null | não | cais preferido, se existir |
| `chegada_prevista` | RFC 3339 (UTC) | sim |  |
| `partida_prevista` | RFC 3339 (UTC) | sim | a ordem com a chegada é regra do C1 |
| `recebida_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "servico_id": "S010",
  "viatura_id": "VIA-0042",
  "tipo_viatura": "URBANO",
  "comprimento_m": 12.0,
  "espaco_preferido": "CAIS03",
  "chegada_prevista": "2026-12-17T10:30:00.000Z",
  "partida_prevista": "2026-12-17T10:45:00.000Z",
  "recebida_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.5 ElementoConfiguracao

- Tópico: `configuracao` (compactado; chave `TIPO:id`)
- Tipo do envelope: `elemento_configuracao`
- Exemplo: `testdata/elemento_espaco.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `tipo` | enum `TipoElemento` | sim | PARQUE, ESPACO, FONTE, ATUADOR, VIA |
| `id` | string | sim | identificador do elemento |
| `versao` | inteiro ≥ 1 | sim | versão do elemento |
| `removido` | booleano | não | true marca a remoção; o `dados` pode então faltar |
| `dados` | JSON | sim (exceto elementos removidos) | struct do tipo indicado; lida com `Parque()`, `Espaco()`, `Fonte()`, `Atuador()` |

```json
{
  "tipo": "ESPACO",
  "id": "CAIS03",
  "versao": 1,
  "removido": false,
  "dados": {
    "espaco_id": "CAIS03",
    "tipo": "CAIS",
    "designacao": "Cais 3",
    "zona": "Norte",
    "capacidade": 1,
    "comprimento_max_m": 12.5,
    "tipos_viatura": [
      "URBANO",
      "INTERURBANO"
    ],
    "estado_operacional": "ATIVO"
  }
}
```

### 4.6 Parque (em `dados`)

- Tópico: dentro de `configuracao`
- Tipo do envelope: —
- Exemplo: `testdata/elemento_parque.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `parque_id` | string | sim |  |
| `designacao` | string | sim |  |
| `capacidade_viaturas` | inteiro ≥ 1 | sim |  |

```json
{
  "tipo": "PARQUE",
  "id": "CCTB",
  "versao": 1,
  "removido": false,
  "dados": {
    "parque_id": "CCTB",
    "designacao": "Terminal de demonstração (dados fictícios)",
    "capacidade_viaturas": 12
  }
}
```

### 4.7 Espaco (em `dados`)

- Tópico: dentro de `configuracao`
- Tipo do envelope: —
- Exemplo: `testdata/elemento_espaco.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `espaco_id` | string | sim |  |
| `tipo` | enum `TipoEspaco` | sim | CAIS, LUGAR, ACESSO |
| `designacao` | string | sim |  |
| `zona` | string | não |  |
| `capacidade` | inteiro ≥ 1 | sim |  |
| `comprimento_max_m` | número > 0 | null | não |  |
| `tipos_viatura` | lista de `TipoViatura` | não |  |
| `estado_operacional` | enum `EstadoOperacional` | sim | ATIVO, MANUTENCAO, FECHADO |

```json
{
  "tipo": "ESPACO",
  "id": "CAIS03",
  "versao": 1,
  "removido": false,
  "dados": {
    "espaco_id": "CAIS03",
    "tipo": "CAIS",
    "designacao": "Cais 3",
    "zona": "Norte",
    "capacidade": 1,
    "comprimento_max_m": 12.5,
    "tipos_viatura": [
      "URBANO",
      "INTERURBANO"
    ],
    "estado_operacional": "ATIVO"
  }
}
```

### 4.8 Fonte (em `dados`)

- Tópico: dentro de `configuracao`
- Tipo do envelope: —
- Exemplo: `testdata/elemento_fonte.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `fonte_id` | string | sim |  |
| `tipo_fonte` | enum `TipoFonte` | sim | SENSOR_VAGA, CANCELA, GPS |
| `espaco_id` | string | sim |  |
| `ativa` | booleano | não |  |
| `identificador_externo` | string | null | não |  |

```json
{
  "tipo": "FONTE",
  "id": "SENSOR-CAIS01",
  "versao": 1,
  "removido": false,
  "dados": {
    "fonte_id": "SENSOR-CAIS01",
    "tipo_fonte": "SENSOR_VAGA",
    "espaco_id": "CAIS01",
    "ativa": true,
    "identificador_externo": null
  }
}
```

### 4.9 Atuador (em `dados`)

- Tópico: dentro de `configuracao`
- Tipo do envelope: —
- Exemplo: `testdata/elemento_atuador.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `atuador_id` | string | sim |  |
| `tipo` | enum `TipoAtuador` | sim | só `SINALIZACAO` (RNF12, decisão D2) |
| `espaco_id` | string | sim |  |
| `ativo` | booleano | não |  |

```json
{
  "tipo": "ATUADOR",
  "id": "PAINEL-CAIS03",
  "versao": 1,
  "removido": false,
  "dados": {
    "atuador_id": "PAINEL-CAIS03",
    "tipo": "SINALIZACAO",
    "espaco_id": "CAIS03",
    "ativo": true
  }
}
```

### 4.10 EstadoEspacoMsg

- Tópico: `estado`
- Tipo do envelope: `estado_espaco`
- Exemplo: `testdata/estado_espaco.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `espaco_id` | string | sim | chave da mensagem |
| `estado` | enum `EstadoEspaco` | sim | OCUPADO, LIVRE, DESCONHECIDO |
| `sync_status` | enum `SyncStatus` | sim | SINCRONIZADO, DESATUALIZADO, INDISPONIVEL |
| `ultimo_evento_id` | string | null | não |  |
| `ultimo_evento_em` | RFC 3339 (UTC) | null | não |  |
| `alterado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "espaco_id": "CAIS01",
  "estado": "OCUPADO",
  "sync_status": "SINCRONIZADO",
  "ultimo_evento_id": "EV-000123",
  "ultimo_evento_em": "2026-12-17T10:30:00.123Z",
  "alterado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.11 EstadoParqueMsg

- Tópico: `estado` (chave `PARQUE:<parque_id>`)
- Tipo do envelope: `estado_parque`
- Exemplo: `testdata/estado_parque.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `parque_id` | string | sim |  |
| `ocupados` | inteiro ≥ 0 | sim | acima da capacidade é anomalia (CAPACIDADE_EXCEDIDA), não erro de contrato |
| `capacidade` | inteiro ≥ 1 | sim |  |
| `alterado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "parque_id": "CCTB",
  "ocupados": 7,
  "capacidade": 12,
  "alterado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.12 Previsao

- Tópico: `previsoes` (chave `TIPO:<tipo_espaco>`)
- Tipo do envelope: `previsao`
- Exemplo: `testdata/previsao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `previsao_id` | string | sim |  |
| `tipo_espaco` | enum `TipoEspaco` | sim |  |
| `calculada_em` | RFC 3339 (UTC) | sim |  |
| `pontos` | lista de PontoPrevisao | sim | cada ponto: horizonte_min ≥ 0, ocupacao_prevista ≥ 0, capacidade ≥ 1, taxa ≥ 0, risco_saturacao (booleano) |

```json
{
  "previsao_id": "PR-0001",
  "tipo_espaco": "CAIS",
  "calculada_em": "2026-12-17T10:30:00.123Z",
  "pontos": [
    {
      "horizonte_min": 15,
      "ocupacao_prevista": 1,
      "capacidade": 1,
      "taxa": 1.0,
      "risco_saturacao": true
    },
    {
      "horizonte_min": 30,
      "ocupacao_prevista": 0,
      "capacidade": 1,
      "taxa": 0.0,
      "risco_saturacao": false
    }
  ]
}
```

### 4.13 EventoAlocacao

- Tópico: `alocacoes` (chave `espaco_id`)
- Tipo do envelope: `evento_alocacao`
- Exemplo: `testdata/evento_alocacao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `tipo` | enum `TipoEventoAlocacao` | sim | ATRIBUICAO, PROPOSTA_REALOCACAO, DECISAO, INICIO, TERMINO, CONFLITO, SEM_ESPACO |
| `atribuicao` | objeto Atribuicao | null | não | quando existe, valida-se como Atribuicao |
| `espaco_id` | string | não |  |
| `servico_id` | string | não |  |
| `descricao` | string | não |  |
| `ocorrido_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "tipo": "ATRIBUICAO",
  "atribuicao": {
    "atribuicao_id": "AT-0001",
    "servico_id": "S010",
    "espaco_id": "CAIS03",
    "inicio_previsto": "2026-12-17T10:30:00.000Z",
    "fim_previsto": "2026-12-17T10:45:00.000Z",
    "estado": "ATIVA",
    "motivo": "cais preferido livre",
    "substitui_id": null,
    "ocupado_desde": null,
    "decidido_por": "sistema",
    "decidido_em": "2026-12-17T10:30:00.123Z"
  },
  "espaco_id": "CAIS03",
  "servico_id": "S010",
  "descricao": "Atribuição inicial ao cais preferido",
  "ocorrido_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.14 Atribuicao (em `atribuicao`)

- Tópico: dentro de `alocacoes`
- Tipo do envelope: —
- Exemplo: `testdata/evento_alocacao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `atribuicao_id` | string | sim |  |
| `servico_id` | string | sim |  |
| `espaco_id` | string | sim |  |
| `inicio_previsto` | RFC 3339 (UTC) | sim |  |
| `fim_previsto` | RFC 3339 (UTC) | sim |  |
| `estado` | enum `EstadoAtribuicao` | sim | PROPOSTA, ATIVA, EM_CURSO, TERMINADA, REALOCADA, CANCELADA |
| `motivo` | string | não |  |
| `substitui_id` | string | null | não |  |
| `ocupado_desde` | RFC 3339 (UTC) | null | não |  |
| `decidido_por` | string | não |  |
| `decidido_em` | RFC 3339 (UTC) | não |  |

```json
{
  "tipo": "ATRIBUICAO",
  "atribuicao": {
    "atribuicao_id": "AT-0001",
    "servico_id": "S010",
    "espaco_id": "CAIS03",
    "inicio_previsto": "2026-12-17T10:30:00.000Z",
    "fim_previsto": "2026-12-17T10:45:00.000Z",
    "estado": "ATIVA",
    "motivo": "cais preferido livre",
    "substitui_id": null,
    "ocupado_desde": null,
    "decidido_por": "sistema",
    "decidido_em": "2026-12-17T10:30:00.123Z"
  },
  "espaco_id": "CAIS03",
  "servico_id": "S010",
  "descricao": "Atribuição inicial ao cais preferido",
  "ocorrido_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.15 Alerta

- Tópico: `alertas` (chave `alerta_id`)
- Tipo do envelope: `alerta`
- Exemplo: `testdata/alerta.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `alerta_id` | string | sim |  |
| `regra_id` | string | sim |  |
| `regra_versao` | inteiro ≥ 1 | sim |  |
| `severidade` | enum `Severidade` | sim | INFO, AVISO, CRITICO |
| `referencia` | string | não | espaço, serviço ou outro objeto a que o alerta se refere |
| `titulo` | string | sim |  |
| `descricao` | string | não |  |
| `estado` | enum `EstadoAlerta` | sim | ATIVO, RECONHECIDO, RESOLVIDO |
| `emitido_em` | RFC 3339 (UTC) | sim |  |
| `alterado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "alerta_id": "AL-0001",
  "regra_id": "CONFLITO_CAIS",
  "regra_versao": 1,
  "severidade": "AVISO",
  "referencia": "CAIS03",
  "titulo": "Conflito no CAIS03",
  "descricao": "S010 ocupa o CAIS03 para além da hora prevista",
  "estado": "ATIVO",
  "emitido_em": "2026-12-17T10:30:00.123Z",
  "alterado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.16 Indicador

- Tópico: `indicadores` (chave `nome|ambito`)
- Tipo do envelope: `indicador`
- Exemplo: `testdata/indicador.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `nome` | string | sim |  |
| `ambito` | string | sim |  |
| `valor` | número | sim |  |
| `unidade` | string | não |  |
| `periodo_inicio` | RFC 3339 (UTC) | sim |  |
| `periodo_fim` | RFC 3339 (UTC) | sim |  |
| `valor_anterior` | número | null | não |  |
| `variacao_pct` | número | null | não |  |
| `calculado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "nome": "taxa_ocupacao",
  "ambito": "CAIS03",
  "valor": 0.62,
  "unidade": "%",
  "periodo_inicio": "2026-12-17T10:00:00.000Z",
  "periodo_fim": "2026-12-17T10:45:00.000Z",
  "valor_anterior": 0.55,
  "variacao_pct": 12.7,
  "calculado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.17 ComandoGestor

- Tópico: `comandos-gestor` (chave `correlacao_id`)
- Tipo do envelope: `comando_gestor`
- Exemplo: `testdata/comando_gestor.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `comando` | string | sim | ex.: `alocacao.confirmar_realocacao`; o prefixo decide o destinatário |
| `utilizador` | string | sim |  |
| `parametros` | JSON | não | se vier, tem de ser JSON válido |

```json
{
  "comando": "alocacao.confirmar_realocacao",
  "utilizador": "gestor1",
  "parametros": {
    "atribuicao_id": "AT-0002"
  }
}
```

### 4.18 RespostaGestor

- Tópico: `respostas-gestor` (chave `<origem>/<instancia>`)
- Tipo do envelope: `resposta_gestor`
- Exemplo: `testdata/resposta_gestor.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `sucesso` | booleano | sim |  |
| `codigo` | enum `CodigoResposta` | sim | OK, INVALIDO, NAO_ENCONTRADO, CONFLITO, PROIBIDO, ERRO_INTERNO (DUPLICADO não se aplica ao Gestor) |
| `erro` | string | não |  |
| `dados` | JSON | não |  |

```json
{
  "sucesso": true,
  "codigo": "OK",
  "erro": "",
  "dados": {
    "atribuicao_id": "AT-0002"
  }
}
```

### 4.19 PedidoBD

- Tópico: `pedidos-bd` (chave de ordenação ou `pedido_id`)
- Tipo do envelope: `pedido_bd`
- Exemplo: `testdata/pedido_bd.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `pedido_id` | string | sim | igual ao `correlacao_id` do envelope |
| `operacao` | string | sim | nome de uma operação da lista fechada do C9 |
| `chave_ordenacao` | string | sim |  |
| `parametros` | JSON | não | usados com `?` no C9; nunca se constrói SQL a partir deles |

```json
{
  "pedido_id": "01JF000000000000000000000A",
  "operacao": "estado.ler_espaco",
  "chave_ordenacao": "CAIS01",
  "parametros": {
    "espaco_id": "CAIS01"
  }
}
```

### 4.20 RespostaBD

- Tópico: `respostas-bd` (chave `<origem>/<instancia>`)
- Tipo do envelope: `resposta_bd`
- Exemplo: `testdata/resposta_bd.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `pedido_id` | string | sim |  |
| `sucesso` | booleano | sim |  |
| `codigo` | enum `CodigoResposta` | sim | os do Gestor mais DUPLICADO |
| `erro` | string | não |  |
| `dados` | JSON | não |  |

```json
{
  "pedido_id": "01JF000000000000000000000A",
  "sucesso": true,
  "codigo": "OK",
  "erro": "",
  "dados": {
    "espaco_id": "CAIS01",
    "estado": "OCUPADO"
  }
}
```

### 4.21 ComandoAtuacao

- Tópico: `comandos-atuacao` (compactado; chave `atuador_id`)
- Tipo do envelope: `comando_atuacao`
- Exemplo: `testdata/comando_atuacao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `comando_id` | string | sim |  |
| `atuador_id` | string | sim | só atuadores do tipo SINALIZACAO |
| `estado_desejado` | enum `EstadoSinalizacao` | sim | LIVRE, ATRIBUIDO, OCUPADO, ALERTA |
| `texto` | string | não | texto a mostrar no painel, ex.: `S011` |
| `versao` | inteiro ≥ 1 | sim |  |
| `emitido_em` | RFC 3339 (UTC) | sim |  |
| `validade_s` | inteiro ≥ 1 | sim | segundos |

```json
{
  "comando_id": "CMD-0001",
  "atuador_id": "PAINEL-CAIS03",
  "estado_desejado": "ATRIBUIDO",
  "texto": "S011",
  "versao": 2,
  "emitido_em": "2026-12-17T10:30:00.123Z",
  "validade_s": 60
}
```

### 4.22 ConfirmacaoAtuacao

- Tópico: `confirmacoes-atuacao` (chave `atuador_id`)
- Tipo do envelope: `confirmacao_atuacao`
- Exemplo: `testdata/confirmacao_atuacao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `comando_id` | string | sim |  |
| `atuador_id` | string | sim |  |
| `versao` | inteiro ≥ 1 | sim |  |
| `resultado` | enum `EstadoComando` | sim | PENDENTE, CONFIRMADO, FALHADO, EXPIRADO, RECUSADO |
| `estado_lido` | enum `EstadoSinalizacao` | null | não |  |
| `latencia_ms` | inteiro ≥ 0 | sim |  |
| `erro` | string | não |  |
| `confirmado_em` | RFC 3339 (UTC) | sim |  |

```json
{
  "comando_id": "CMD-0001",
  "atuador_id": "PAINEL-CAIS03",
  "versao": 2,
  "resultado": "CONFIRMADO",
  "estado_lido": "ATRIBUIDO",
  "latencia_ms": 120,
  "erro": "",
  "confirmado_em": "2026-12-17T10:30:00.123Z"
}
```

### 4.23 ResultadoSimulacao

- Tópico: `simulacao-resultados` (chave `cenario_id`)
- Tipo do envelope: `resultado_simulacao`
- Exemplo: `testdata/resultado_simulacao.json`

| Campo | Tipo | Obrigatório | Regra / nota |
|---|---|---|---|
| `cenario_id` | string | sim |  |
| `resultado_id` | string | sim |  |
| `semente` | inteiro 64 bits | não | semente da simulação (reprodutibilidade, RNF11) |
| `metricas` | mapa string → número | não | ver a tabela abaixo |
| `comparacao` | mapa string → número | não | diferença absoluta face à referência neutra (mesma fotografia e duração, multiplicador 1, sem cais fechados); nulo se não houver |
| `concluido_em` | RFC 3339 (UTC) | sim |  |

Métricas (T35). As percentagens vão de 0 a 100; as contas estão em `cmd/c7-simulacao/motor.go`.

| Métrica | Significado |
|---|---|
| `servidos`, `nao_servidos` | chegadas que tiveram cais; as que esperaram 30 min sem ter |
| `pct_no_preferido` | dos servidos com cais preferido, os que ficaram nele |
| `espera_media_min`, `espera_max_min` | espera dos servidos, com os que não esperaram a contar zero |
| `ocupacao_max_pct`, `ocupacao_media_pct` | cais ocupados sobre cais ativos, durante a janela do cenário |
| `conflitos` | chegadas com o cais preferido ocupado por quem já devia ter saído (a regra do C4) |

Comandos: `simulacao.criar_referencia{nome}`, `simulacao.criar_cenario{nome, referencia_id, semente, parametros, cenario_anterior?}`, `simulacao.executar{cenario_id}`, `simulacao.listar`, `simulacao.obter{cenario_id}`, `simulacao.comparar{cenario_a, cenario_b}`. Os campos estão em `api/openapi.yaml`.

```json
{
  "cenario_id": "demo",
  "resultado_id": "RS-0001",
  "semente": 7,
  "metricas": {
    "servidos": 58
  },
  "comparacao": {
    "servidos": -2
  },
  "concluido_em": "2026-12-17T10:30:00.123Z"
}
```

### Identificador da viatura (RNF05, T34)

O `viatura_id` em claro só existe à entrada do C1 (evento físico e resposta de `GET /escalas`). Em `eventos-validados` e em `escalas` vai o pseudónimo: `P-` e 16 caracteres hexadecimais de HMAC-SHA256 com `SEGREDO_PSEUDONIMIZACAO`, por exemplo `P-9f86d081884c7d65`. Em `anomalias`, o `payload_original` leva `"[removido]"` no lugar do valor. Mudar o segredo muda todos os pseudónimos: os novos deixam de se ligar aos antigos.

## 5. Exemplos inválidos

Usados pelos testes para confirmar o motivo devolvido pelo C1:

| Ficheiro | Motivo | Campo |
|---|---|---|
| `evento_sem_espaco.json` | `CAMPO_EM_FALTA` | `espaco_id` |
| `evento_tipo_invalido.json` | `VALOR_INVALIDO` | `tipo_evento` |
| `evento_estado_incoerente.json` | `VALOR_INVALIDO` | `estado` |

## 6. API externa de escalas (simulador, T09)

O simulador serve a escala horária no lugar do Sistema de Escalas Horárias, que não existe no protótipo. A implementação está em `cmd/simulador/escalas.go`. Os dados são fictícios.

| Método e caminho | Resposta | Notas |
|---|---|---|
| `GET /escalas?desde=<RFC 3339>&ate=<RFC 3339>` | `200` JSON, ou `503` | Serviços com chegada em [`desde`, `ate`). Sem parâmetros: de agora−1 h a agora+24 h. |
| `GET /escalas.csv` (mesmos parâmetros) | `200` `text/csv`, ou `503` | Mesmas colunas do JSON, por ordem, com cabeçalho. |
| `POST /controlo/escalas?disponivel=true\|false` | `200` `{"disponivel": bool}` | Força o estado à mão (demonstrações). `true` responde mesmo dentro de uma janela de indisponibilidade. |
| `GET /estado` | `200` JSON | Contadores do envio de eventos. |

Corpo de `GET /escalas`:

```json
{
  "gerado_em": "2026-12-18T08:00:00.000Z",
  "servicos": [
    { "servico_id": "S011", "viatura_id": "V-S011", "tipo_viatura": "URBANO", "comprimento_m": 12,
      "espaco_preferido": "CAIS03",
      "chegada_prevista": "2026-12-18T08:00:00.000Z", "partida_prevista": "2026-12-18T08:12:00.000Z" }
  ]
}
```

Regras:
- Os instantes são `T0 + offset / velocidade` (com velocidade 1, `T0 + offset`), em UTC com milissegundos.
- `partida_prevista` é a prevista: não inclui o `atraso_partida`, que o gémeo não conhece.
- Ordenação por `chegada_prevista` e depois por `servico_id`.
- `espaco_preferido` é `null` (JSON) ou vazio (CSV) quando o serviço não tem preferência.
- Indisponibilidade: o cenário pode ter `falhas.escalas_indisponivel`, uma lista de `{ "desde", "ate" }` relativos a T0. Dentro de cada intervalo (`desde` inclusivo, `ate` exclusivo), as três rotas de escala respondem `503`. A comparação usa o tempo simulado.

## 7. Operações do C9 (acesso a dados, T17)

O C9 executa operações com nome, cada uma numa transação MySQL. Os pedidos seguem o protocolo de `internal/pedidoresposta` sobre `pedidos-bd` e `respostas-bd`. Os tipos de parâmetros e de resultados estão em `internal/acessobd/tipos_*.go`. Os pedidos repetidos (mesmo `pedido_id`) devolvem a resposta guardada, sem reexecutar. As operações só de leitura não ficam registadas.

Códigos de erro: `NAO_ENCONTRADO`, `CONFLITO` (versão desatualizada, último evento diferente, capacidade excedida, filhos existentes), `DUPLICADO` (chave repetida), `INVALIDO` (parâmetros, valores ou referências inexistentes) e `ERRO_INTERNO` (sem detalhes SQL na resposta).

| Operação | Esquema | Resultado |
|---|---|---|
| `estado.registar_transicao` | estado_virtual | `{}` |
| `estado.obter_espacos` | estado_virtual | lista de `EstadoEspacoMsg` (sync_status = pior das fontes; sem fontes = INDISPONIVEL) |
| `estado.obter_parque` | estado_virtual | `EstadoParqueMsg` |
| `estado.iniciar_parque` | estado_virtual | `EstadoParqueMsg` (mantém a ocupação) |
| `estado.obter_posicoes` | estado_virtual | mapa partição → última posição |
| `estado.atualizar_sincronizacao` | estado_virtual | `{}` |
| `estado.obter_sincronizacao` | estado_virtual | lista de `Sincronizacao` |
| `estado.limpar_projecao` | estado_virtual | `{apagados}` (exige `confirmacao: "APAGAR"`) |
| `topologia.listar` | topologia | `TopologiaCompleta` |
| `topologia.esta_vazia` | topologia | `{vazia}` |
| `topologia.gravar_parque` / `gravar_espaco` / `gravar_fonte` / `gravar_atuador` | topologia | elemento com a nova `versao` |
| `topologia.remover_elemento` | topologia | `{}` |
| `topologia.atribuicoes_ativas_no_espaco` | topologia, alocacao | `{n}` (estados PROPOSTA, ATIVA, EM_CURSO) |
| `leitura.aplicar_projecoes` | leitura | `{}` (lote numa só transação) |
| `leitura.carregar` | leitura | projeções dos tipos pedidos e todas as posições |
| `leitura.obter_utilizador` | leitura | `Utilizador` (com o hash; só o C0 o recebe) |
| `leitura.criar_utilizador` | leitura | `{}` |
| `leitura.contar_utilizadores` | leitura | `{n}` |
| `leitura.criar_sessao` | leitura | `{}` (só o hash do token) |
| `leitura.tocar_sessao` | leitura | `Sessao` renovada, ou NAO_ENCONTRADO se terminada ou expirada |
| `leitura.terminar_sessao` | leitura | `{}` |
| `leitura.registar_auditoria` | leitura | `{auditoria_id}` |
| `leitura.concluir_auditoria` | leitura | `{}` |
| `exportacao.consultar_movimentos` / `consultar_indicadores` / `consultar_anomalias` | estado_virtual / indicadores | `{linhas, proximo}`, no máximo 2000 linhas por página; `proximo` nulo na última |
| `exportacao.registar` | indicadores | `{}` (exportação e auditoria CRIADA na mesma transação) |
| `exportacao.registar_descarga` | indicadores | `{exportacao_id, tipo, formato}` (auditoria DESCARREGADA), ou NAO_ENCONTRADO |
| `exportacao.anonimizar_antigos` | estado_virtual, alocacao | `{eventos, escalas, restam}` |

Regras:
- `estado.registar_transicao` corre numa transação: evento processado (chave primária: repetido = DUPLICADO), estado do espaço (só muda se o último evento for o esperado), contador do parque (ultrapassar a capacidade = CONFLITO, e nada fica gravado) e sincronização da fonte.
- `topologia.gravar_*` com `versao_esperada` 0 cria (versão 1); com um número edita e incrementa a versão. Se a versão já não coincidir: CONFLITO.
- `topologia.remover_elemento` com ligações (fontes, atuadores, vias) a um espaço: CONFLITO.
