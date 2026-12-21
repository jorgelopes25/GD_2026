# T03 — Contratos das mensagens (`internal/mensagens`)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T01 (pode avançar com os pressupostos por omissão) | transversal | RNF02, RNF08 |

## Objetivo
Criar o pacote Go `internal/mensagens` com o envelope, uma struct por tipo de mensagem, os enums e a validação. É o contrato que **todos** os serviços importam. Documentá-lo em `docs/contratos.md`.

## Ficheiros a criar
```
internal/mensagens/envelope.go      Envelope, NovoEnvelope, Desembrulhar, NovoID
internal/mensagens/topicos.go       constantes dos tópicos e dos tipos
internal/mensagens/enums.go         todos os enums + Valido()
internal/mensagens/eventos.go       EventoFisico, EventoValidado, Anomalia, motivos
internal/mensagens/escalas.go       Escala
internal/mensagens/configuracao.go  ElementoConfiguracao, Parque, Espaco, Fonte, Atuador
internal/mensagens/estado.go        EstadoEspacoMsg, EstadoParqueMsg
internal/mensagens/alocacao.go      Atribuicao, EventoAlocacao
internal/mensagens/analise.go       Previsao, Indicador, Alerta
internal/mensagens/comandos.go      ComandoGestor, RespostaGestor, PedidoBD, RespostaBD
internal/mensagens/atuacao.go       ComandoAtuacao, ConfirmacaoAtuacao
internal/mensagens/simulacao.go     ResultadoSimulacao
internal/mensagens/chaves.go        funções de chave de partição
internal/mensagens/*_test.go
internal/mensagens/testdata/*.json  exemplos válidos e inválidos
docs/contratos.md
```

## Especificação

### Envelope
```go
type Envelope struct {
    MensagemID    string          `json:"mensagem_id"`
    Tipo          string          `json:"tipo"`
    VersaoEsquema int             `json:"versao_esquema"`
    Origem        string          `json:"origem"`
    Instancia     string          `json:"instancia"`
    CorrelacaoID  string          `json:"correlacao_id,omitempty"`
    CriadoEm      time.Time       `json:"criado_em"`
    Payload       json.RawMessage `json:"payload"`
}
// NovoEnvelope serializa o payload, gera MensagemID com NovoID() e CriadoEm em UTC truncado ao ms.
func NovoEnvelope(tipo, origem, instancia string, payload any, agora time.Time) (Envelope, error)
// Desembrulhar valida Tipo e VersaoEsquema (só 1 é aceite) e faz Unmarshal do payload para destino.
func Desembrulhar(e Envelope, tipoEsperado string, destino any) error
// NovoID devolve um identificador de 26 caracteres ordenável no tempo (ULID: 48 bits de ms + 80 bits de crypto/rand, Crockford base32). Implementa sem dependências.
func NovoID(agora time.Time) string
```

### Tópicos e tipos (`topicos.go`)
Constantes `TopicoEventosValidados = "eventos-validados"`, … para os 16 tópicos da secção 4 do contexto, mais uma função `Topicos() []string`. Constantes `TipoEventoValidado = "evento_validado"`, … para cada valor da coluna `tipo` da secção 4.

### Enums (`enums.go`)
Todos `type X string` com constantes e um método `Valido() bool`:

| Tipo | Valores |
|---|---|
| `TipoEvento` | `ENTRADA`, `SAIDA`, `OCUPACAO`, `LIBERTACAO` |
| `EstadoEspaco` | `OCUPADO`, `LIVRE`, `DESCONHECIDO` |
| `SyncStatus` | `SINCRONIZADO`, `DESATUALIZADO`, `INDISPONIVEL` |
| `TipoEspaco` | `CAIS`, `LUGAR`, `ACESSO` |
| `TipoFonte` | `SENSOR_VAGA`, `CANCELA`, `GPS` |
| `TipoViatura` | `MINI`, `URBANO`, `INTERURBANO`, `ARTICULADO`, `TURISMO` |
| `EstadoOperacional` | `ATIVO`, `MANUTENCAO`, `FECHADO` |
| `EstadoAtribuicao` | `PROPOSTA`, `ATIVA`, `EM_CURSO`, `TERMINADA`, `REALOCADA`, `CANCELADA` |
| `TipoEventoAlocacao` | `ATRIBUICAO`, `PROPOSTA_REALOCACAO`, `DECISAO`, `INICIO`, `TERMINO`, `CONFLITO`, `SEM_ESPACO` |
| `Severidade` | `INFO`, `AVISO`, `CRITICO` |
| `EstadoAlerta` | `ATIVO`, `RECONHECIDO`, `RESOLVIDO` |
| `MotivoAnomalia` | `JSON_INVALIDO`, `CAMPO_EM_FALTA`, `VALOR_INVALIDO`, `TIMESTAMP_FUTURO`, `TIMESTAMP_ANTIGO`, `SENSOR_DESCONHECIDO`, `FONTE_INATIVA`, `ESPACO_INCOERENTE`, `TIPO_INCOMPATIVEL`, `DUPLICADO`, `FORA_DE_SEQUENCIA`, `FONTE_INDISPONIVEL`, `CAPACIDADE_EXCEDIDA`, `TRANSICAO_INVALIDA` |
| `EstadoSinalizacao` | `LIVRE`, `ATRIBUIDO`, `OCUPADO`, `ALERTA` |
| `EstadoComando` | `PENDENTE`, `CONFIRMADO`, `FALHADO`, `EXPIRADO`, `RECUSADO` |

### Mensagens (campos JSON exatos)
`EventoFisico` (o que chega ao C1, Tabela 5 do relatório):
`evento_id` string, `fonte_id` string, `espaco_id` string, `viatura_id` *string (null permitido), `tipo_evento` TipoEvento, `estado` EstadoEspaco (opcional, `omitempty`), `timestamp` time.Time.

`EventoValidado`: embebe `EventoFisico` (campos no mesmo nível) + `recebido_em` time.Time + `validado_em` time.Time.

`Anomalia`: `anomalia_id`, `motivo` MotivoAnomalia, `detalhe` string, `origem` string (componente), `evento_id` *string, `fonte_id` *string, `espaco_id` *string, `payload_original` json.RawMessage (pode ser JSON inválido guardado como string JSON), `detetado_em`.

`Escala`: `servico_id`, `viatura_id` *string, `tipo_viatura` TipoViatura, `comprimento_m` float64, `espaco_preferido` *string, `chegada_prevista`, `partida_prevista`, `recebida_em`.

`ElementoConfiguracao`: `tipo` (`PARQUE`|`ESPACO`|`FONTE`|`ATUADOR`|`VIA`), `id`, `versao` int, `removido` bool, `dados` json.RawMessage. Funções `(e ElementoConfiguracao) Espaco() (Espaco, error)` etc.
- `Parque`: `parque_id`, `designacao`, `capacidade_viaturas` int.
- `Espaco`: `espaco_id`, `tipo` TipoEspaco, `designacao`, `zona`, `capacidade` int, `comprimento_max_m` *float64, `tipos_viatura` []TipoViatura, `estado_operacional`.
- `Fonte`: `fonte_id`, `tipo_fonte` TipoFonte, `espaco_id`, `ativa` bool, `identificador_externo` *string.
- `Atuador`: `atuador_id`, `tipo` (só `SINALIZACAO`), `espaco_id`, `ativo` bool.

`EstadoEspacoMsg`: `espaco_id`, `estado` EstadoEspaco, `sync_status` SyncStatus, `ultimo_evento_id` *string, `ultimo_evento_em` *time.Time, `alterado_em`.
`EstadoParqueMsg`: `parque_id`, `ocupados` int, `capacidade` int, `alterado_em`.

`Atribuicao`: `atribuicao_id`, `servico_id`, `espaco_id`, `inicio_previsto`, `fim_previsto`, `estado` EstadoAtribuicao, `motivo` string, `substitui_id` *string, `ocupado_desde` *time.Time, `decidido_por` string, `decidido_em`.
`EventoAlocacao`: `tipo` TipoEventoAlocacao, `atribuicao` *Atribuicao, `espaco_id`, `servico_id` string, `descricao` string, `ocorrido_em`.

`Previsao`: `previsao_id`, `tipo_espaco` TipoEspaco, `calculada_em`, `pontos` []PontoPrevisao{`horizonte_min` int, `ocupacao_prevista` int, `capacidade` int, `taxa` float64, `risco_saturacao` bool}.
`Indicador`: `nome`, `ambito`, `valor` float64, `unidade`, `periodo_inicio`, `periodo_fim`, `valor_anterior` *float64, `variacao_pct` *float64, `calculado_em`.
`Alerta`: `alerta_id`, `regra_id`, `regra_versao` int, `severidade`, `referencia`, `titulo`, `descricao`, `estado` EstadoAlerta, `emitido_em`, `alterado_em`.

`ComandoGestor`: `comando` string (ex. `alocacao.confirmar_realocacao`), `utilizador` string, `parametros` json.RawMessage.
`RespostaGestor`: `sucesso` bool, `codigo` string (`OK`, `INVALIDO`, `NAO_ENCONTRADO`, `CONFLITO`, `PROIBIDO`, `ERRO_INTERNO`), `erro` string, `dados` json.RawMessage.
`PedidoBD`: `pedido_id`, `operacao` string, `chave_ordenacao` string, `parametros` json.RawMessage.
`RespostaBD`: `pedido_id`, `sucesso` bool, `codigo` (mesmos códigos + `DUPLICADO`), `erro`, `dados` json.RawMessage.
(Origem, instância e correlação vêm do envelope; em pedidos/respostas `correlacao_id == pedido_id`.)

`ComandoAtuacao`: `comando_id`, `atuador_id`, `estado_desejado` EstadoSinalizacao, `texto` string (ex. "S011"), `versao` int64, `emitido_em`, `validade_s` int.
`ConfirmacaoAtuacao`: `comando_id`, `atuador_id`, `versao`, `resultado` EstadoComando, `estado_lido` *EstadoSinalizacao, `latencia_ms` int, `erro` string, `confirmado_em`.
`ResultadoSimulacao`: `cenario_id`, `resultado_id`, `semente` int64, `metricas` map[string]float64, `comparacao` map[string]float64, `concluido_em`.

### Validação
Cada struct de payload tem `Validar() error` que verifica campos obrigatórios e enums (devolve um erro que diz o campo). `EventoFisico.Validar` devolve `*ErroValidacao{Motivo MotivoAnomalia, Campo string}` para que o C1 saiba o motivo (CAMPO_EM_FALTA ou VALOR_INVALIDO). Regras de tempo **não** ficam aqui (são do C1).
Coerência: em `EventoFisico`, se `estado` vier preenchido, `OCUPACAO` exige `OCUPADO` e `LIBERTACAO` exige `LIVRE`; `ENTRADA`/`SAIDA` exigem `estado` vazio.

### Chaves (`chaves.go`)
`ChaveConfiguracao(tipo, id string) string` → `"ESPACO:CAIS03"`; `ChaveParque(id)` → `"PARQUE:CCTB"`; `ChaveResposta(origem, instancia)` → `"c0-gateway/abc"`; `ChaveIndicador(nome, ambito)` → `"nome|ambito"`.

## Testes
- Ida e volta JSON de cada struct (marshal → unmarshal → igual).
- `testdata/evento_valido.json` (o exemplo da Tabela 5 do relatório com `espaco_id: "CAIS01"`), `evento_sem_espaco.json`, `evento_tipo_invalido.json`, `evento_estado_incoerente.json`: o teste confirma o motivo devolvido.
- `NovoID`: 1000 IDs distintos, ordenados por tempo quando o tempo cresce, 26 caracteres.
- `Desembrulhar` recusa tipo errado e `versao_esquema != 1`.

## `docs/contratos.md`
Tabela de tópicos (copiar a secção 4 do contexto), o envelope, e para cada tipo: campos, obrigatório sim/não, exemplo JSON. Gera os exemplos a partir de `testdata/` (copiar o conteúdo). Acrescenta a frase: "Este documento substitui a Tabela 28 do relatório M2."

## Verificação
```bash
go test ./internal/mensagens/... -v
go vet ./internal/mensagens/...
```
Todos os testes passam; `docs/contratos.md` tem uma secção por tipo de mensagem.

## Não fazer
- Nenhuma dependência externa (nem bibliotecas de UUID/ULID).
- Não ponhas lógica de negócio (regras de transição, deduplicação) neste pacote.
