# T05 — Completar os esquemas SQL

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T01 (pressupostos por omissão chegam) | C9 / todos | RNF04, RNF05, RNF06, RNF10, RNF11 |

## Objetivo
Acrescentar as tabelas e colunas que faltam para o MVP, **sem editar** os ficheiros `01`–`07`, que já correram.

## Antes de começar
Lê todos os ficheiros em `sql/`. Confirma que `MYSQL_ROOT_PASSWORD` está em `.env`.

## Ficheiros a criar (exatamente estes nomes)
```
sql/operacional/08_controlo.sql
sql/operacional/09_permissoes_controlo.sh
sql/operacional/10_topologia_extra.sql
sql/operacional/11_estado_extra.sql
sql/operacional/12_alocacao_extra.sql
sql/operacional/13_indicadores_extra.sql
sql/operacional/14_leitura_extra.sql
sql/simulacao/03_simulacao_extra.sql
```
Os `.sh` têm de ser executáveis (`chmod +x`) e seguir o modelo de `02_utilizador_c9.sh`.

## Especificação (DDL alvo)
Usa `CREATE TABLE IF NOT EXISTS`. Todos os `DATETIME(3)` em UTC. Um comentário por tabela com dono e objeto 4SRS.

**08_controlo.sql** — dono C9:
```sql
CREATE DATABASE IF NOT EXISTS controlo CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE TABLE IF NOT EXISTS controlo.pedido_processado (
  pedido_id     VARCHAR(64)  NOT NULL,
  origem        VARCHAR(64)  NOT NULL,
  operacao      VARCHAR(100) NOT NULL,
  resposta      JSON         NOT NULL,       -- devolvida outra vez se o pedido se repetir
  processado_em DATETIME(3)  NOT NULL,
  PRIMARY KEY (pedido_id),
  INDEX ix_processado (processado_em)        -- limpeza periódica (> 24 h)
);
```
**09_permissoes_controlo.sh**: `GRANT SELECT, INSERT, UPDATE, DELETE ON controlo.* TO 'c9'@'%'; FLUSH PRIVILEGES;`

**10_topologia_extra.sql** — dono C3, objetos O2.4.1.d–O2.4.4.d:
```sql
ALTER TABLE topologia.espaco
  ADD COLUMN zona               VARCHAR(30)   NULL AFTER designacao,
  ADD COLUMN capacidade         INT           NOT NULL DEFAULT 1 AFTER zona,
  ADD COLUMN comprimento_max_m  DECIMAL(5,2)  NULL AFTER capacidade,
  ADD COLUMN tipos_viatura      JSON          NULL AFTER comprimento_max_m,   -- ex.: ["URBANO","ARTICULADO"]
  ADD COLUMN estado_operacional ENUM('ATIVO','MANUTENCAO','FECHADO') NOT NULL DEFAULT 'ATIVO' AFTER tipos_viatura,
  ADD CONSTRAINT ck_espaco_capacidade CHECK (capacidade > 0);

ALTER TABLE topologia.fonte
  ADD COLUMN identificador_externo VARCHAR(128) NULL AFTER espaco_id,       -- ex.: UUID do telemóvel ZIG SIM
  ADD UNIQUE KEY uq_fonte_identificador (identificador_externo);

CREATE TABLE IF NOT EXISTS topologia.parque (
  parque_id           VARCHAR(64)  NOT NULL,
  designacao          VARCHAR(100) NOT NULL,
  capacidade_viaturas INT          NOT NULL,
  versao              INT          NOT NULL DEFAULT 1,
  PRIMARY KEY (parque_id),
  CONSTRAINT ck_parque_capacidade CHECK (capacidade_viaturas > 0)
);

CREATE TABLE IF NOT EXISTS topologia.via (                -- O2.4.3.d Rede de Circulação Interna
  via_id            VARCHAR(64)  NOT NULL,
  origem_espaco_id  VARCHAR(64)  NOT NULL,
  destino_espaco_id VARCHAR(64)  NOT NULL,
  comprimento_m     DECIMAL(7,2) NULL,
  sentido           ENUM('UNICO','DUPLO') NOT NULL DEFAULT 'DUPLO',
  versao            INT          NOT NULL DEFAULT 1,
  PRIMARY KEY (via_id),
  CONSTRAINT fk_via_origem  FOREIGN KEY (origem_espaco_id)  REFERENCES topologia.espaco (espaco_id),
  CONSTRAINT fk_via_destino FOREIGN KEY (destino_espaco_id) REFERENCES topologia.espaco (espaco_id)
);
```

**11_estado_extra.sql** — dono C2 (O1.2.1.d):
```sql
CREATE TABLE IF NOT EXISTS estado_virtual.ocupacao_parque (
  parque_id        VARCHAR(64) NOT NULL,
  ocupados         INT         NOT NULL DEFAULT 0,
  capacidade       INT         NOT NULL,
  ultimo_evento_id VARCHAR(64) NULL,
  ultimo_evento_em DATETIME(3) NULL,
  atualizado_em    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (parque_id),
  CONSTRAINT ck_ocupacao_limites CHECK (ocupados >= 0 AND ocupados <= capacidade)   -- RNF06 na própria BD
);
```

**12_alocacao_extra.sql** — dono C4 (O2.1.2.d):
```sql
CREATE TABLE IF NOT EXISTS alocacao.escala (
  servico_id       VARCHAR(64)  NOT NULL,
  viatura_id       VARCHAR(64)  NULL,               -- RNF05
  tipo_viatura     ENUM('MINI','URBANO','INTERURBANO','ARTICULADO','TURISMO') NOT NULL,
  comprimento_m    DECIMAL(5,2) NOT NULL,
  espaco_preferido VARCHAR(64)  NULL,
  chegada_prevista DATETIME(3)  NOT NULL,
  partida_prevista DATETIME(3)  NOT NULL,
  recebida_em      DATETIME(3)  NOT NULL,
  PRIMARY KEY (servico_id),
  INDEX ix_chegada (chegada_prevista),
  CONSTRAINT ck_escala_periodo CHECK (partida_prevista > chegada_prevista)
);

CREATE TABLE IF NOT EXISTS alocacao.atribuicao (          -- O2.1.2.d Registo de Atribuições e Realocações (Sabedoria)
  atribuicao_id   VARCHAR(64)  NOT NULL,
  servico_id      VARCHAR(64)  NOT NULL,
  espaco_id       VARCHAR(64)  NOT NULL,
  inicio_previsto DATETIME(3)  NOT NULL,
  fim_previsto    DATETIME(3)  NOT NULL,
  estado          ENUM('PROPOSTA','ATIVA','EM_CURSO','TERMINADA','REALOCADA','CANCELADA') NOT NULL,
  motivo          VARCHAR(255) NULL,
  substitui_id    VARCHAR(64)  NULL,
  ocupado_desde   DATETIME(3)  NULL,
  decidido_por    VARCHAR(64)  NOT NULL,                  -- 'SISTEMA' ou o utilizador
  decidido_em     DATETIME(3)  NOT NULL,
  criada_em       DATETIME(3)  NOT NULL,
  atualizada_em   DATETIME(3)  NOT NULL,
  PRIMARY KEY (atribuicao_id),
  INDEX ix_espaco_periodo (espaco_id, inicio_previsto, fim_previsto),
  INDEX ix_servico (servico_id),
  INDEX ix_estado (estado),
  CONSTRAINT fk_atribuicao_escala FOREIGN KEY (servico_id) REFERENCES alocacao.escala (servico_id)
);
```

**13_indicadores_extra.sql** — dono C6 (O3.1.2.d, O3.2.1.d, O3.2.3.d, O3.3.3.d, O3.3.4.d):
```sql
ALTER TABLE indicadores.anomalia_evento
  ADD COLUMN anomalia_uid VARCHAR(64) NULL AFTER anomalia_id,
  ADD COLUMN fonte_id     VARCHAR(64) NULL AFTER evento_id,
  ADD COLUMN espaco_id    VARCHAR(64) NULL AFTER fonte_id,
  ADD COLUMN origem       VARCHAR(30) NULL AFTER espaco_id,
  ADD UNIQUE KEY uq_anomalia_uid (anomalia_uid),
  ADD INDEX ix_fonte (fonte_id, detetado_em);

CREATE TABLE IF NOT EXISTS indicadores.indicador_utilizacao (
  indicador_id   BIGINT        NOT NULL AUTO_INCREMENT,
  nome           VARCHAR(60)   NOT NULL,
  ambito         VARCHAR(80)   NOT NULL,     -- TERMINAL | TIPO:CAIS | ZONA:NORTE | ESPACO:CAIS03 | FONTE:SENSOR-X
  valor          DECIMAL(14,4) NOT NULL,
  unidade        VARCHAR(20)   NOT NULL,
  periodo_inicio DATETIME(3)   NOT NULL,
  periodo_fim    DATETIME(3)   NOT NULL,
  calculado_em   DATETIME(3)   NOT NULL,
  PRIMARY KEY (indicador_id),
  UNIQUE KEY uq_indicador (nome, ambito, periodo_fim)
);

CREATE TABLE IF NOT EXISTS indicadores.regra_alerta (
  regra_id    VARCHAR(64)   NOT NULL,
  versao      INT           NOT NULL,
  nome        VARCHAR(100)  NOT NULL,
  tipo        ENUM('LIMIAR','EVENTO') NOT NULL,
  metrica     VARCHAR(100)  NOT NULL,        -- nome do indicador, ou tipo de evento (ver T32)
  ambito      VARCHAR(80)   NULL,
  operador    ENUM('>','>=','<','<=','=') NULL,
  limiar      DECIMAL(14,4) NULL,
  duracao_s   INT           NOT NULL DEFAULT 0,
  severidade  ENUM('INFO','AVISO','CRITICO') NOT NULL,
  ativa       BOOLEAN       NOT NULL DEFAULT TRUE,
  criada_por  VARCHAR(64)   NOT NULL,
  criada_em   DATETIME(3)   NOT NULL,
  PRIMARY KEY (regra_id, versao)
);

CREATE TABLE IF NOT EXISTS indicadores.alerta_emitido (
  alerta_id       VARCHAR(64)  NOT NULL,
  regra_id        VARCHAR(64)  NOT NULL,
  regra_versao    INT          NOT NULL,
  severidade      ENUM('INFO','AVISO','CRITICO') NOT NULL,
  referencia      VARCHAR(100) NOT NULL,       -- ex.: ESPACO:CAIS03
  titulo          VARCHAR(150) NOT NULL,
  descricao       VARCHAR(500) NOT NULL,
  estado          ENUM('ATIVO','RECONHECIDO','RESOLVIDO') NOT NULL,
  emitido_em      DATETIME(3)  NOT NULL,
  reconhecido_por VARCHAR(64)  NULL,
  reconhecido_em  DATETIME(3)  NULL,
  resolvido_em    DATETIME(3)  NULL,
  PRIMARY KEY (alerta_id),
  INDEX ix_estado (estado, emitido_em),
  INDEX ix_regra_ref (regra_id, referencia, estado)
);

CREATE TABLE IF NOT EXISTS indicadores.exportacao (
  exportacao_id VARCHAR(64)  NOT NULL,
  tipo          ENUM('MOVIMENTOS','INDICADORES','ANOMALIAS') NOT NULL,
  formato       ENUM('CSV','JSON') NOT NULL,
  desde         DATETIME(3)  NOT NULL,
  ate           DATETIME(3)  NOT NULL,
  ficheiro      VARCHAR(255) NOT NULL,
  linhas        INT          NOT NULL,
  pedida_por    VARCHAR(64)  NOT NULL,
  criada_em     DATETIME(3)  NOT NULL,
  PRIMARY KEY (exportacao_id)
);

CREATE TABLE IF NOT EXISTS indicadores.auditoria_exportacao (
  auditoria_id  BIGINT      NOT NULL AUTO_INCREMENT,
  exportacao_id VARCHAR(64) NOT NULL,
  acao          ENUM('CRIADA','DESCARREGADA') NOT NULL,
  utilizador    VARCHAR(64) NOT NULL,
  em            DATETIME(3) NOT NULL,
  PRIMARY KEY (auditoria_id),
  CONSTRAINT fk_auditoria_exportacao FOREIGN KEY (exportacao_id) REFERENCES indicadores.exportacao (exportacao_id)
);
```

**14_leitura_extra.sql** — dono C0:
```sql
-- leitura.estado_espaco (07) é substituída pela projeção genérica abaixo.
DROP TABLE IF EXISTS leitura.estado_espaco;

CREATE TABLE IF NOT EXISTS leitura.projecao (
  tipo          VARCHAR(30)  NOT NULL,   -- ESPACO | PARQUE | ATRIBUICAO | ALERTA | PREVISAO | INDICADOR | SIMULACAO | CONFIGURACAO
  chave         VARCHAR(120) NOT NULL,
  dados         JSON         NOT NULL,
  atualizado_em DATETIME(3)  NOT NULL,
  PRIMARY KEY (tipo, chave)
);

CREATE TABLE IF NOT EXISTS leitura.utilizador (
  utilizador         VARCHAR(64)  NOT NULL,
  hash_palavra_passe VARCHAR(100) NOT NULL,       -- bcrypt
  papel              ENUM('GESTOR','CONSULTA') NOT NULL,
  ativo              BOOLEAN      NOT NULL DEFAULT TRUE,
  criado_em          DATETIME(3)  NOT NULL,
  PRIMARY KEY (utilizador)
);

CREATE TABLE IF NOT EXISTS leitura.sessao (
  token_hash       CHAR(64)    NOT NULL,           -- SHA-256 hex do token; o token nunca é guardado
  utilizador       VARCHAR(64) NOT NULL,
  criada_em        DATETIME(3) NOT NULL,
  ultimo_acesso_em DATETIME(3) NOT NULL,
  expira_em        DATETIME(3) NOT NULL,
  terminada        BOOLEAN     NOT NULL DEFAULT FALSE,
  PRIMARY KEY (token_hash),
  INDEX ix_expira (expira_em),
  CONSTRAINT fk_sessao_utilizador FOREIGN KEY (utilizador) REFERENCES leitura.utilizador (utilizador)
);

CREATE TABLE IF NOT EXISTS leitura.auditoria_comando (    -- RNF04: quem fez cada alteração
  auditoria_id  BIGINT       NOT NULL AUTO_INCREMENT,
  correlacao_id VARCHAR(64)  NOT NULL,
  utilizador    VARCHAR(64)  NOT NULL,
  comando       VARCHAR(100) NOT NULL,
  parametros    JSON         NOT NULL,
  sucesso       BOOLEAN      NULL,
  erro          VARCHAR(500) NULL,
  em            DATETIME(3)  NOT NULL,
  PRIMARY KEY (auditoria_id),
  INDEX ix_utilizador (utilizador, em)
);
```

**sql/simulacao/03_simulacao_extra.sql** — dono C7 (O4.1.1.d, O4.1.2.d):
```sql
ALTER TABLE simulacao.cenario
  ADD COLUMN versao        INT          NOT NULL DEFAULT 1,
  ADD COLUMN referencia_id VARCHAR(64)  NULL,
  ADD COLUMN estado        ENUM('CRIADO','EM_EXECUCAO','CONCLUIDO','FALHADO') NOT NULL DEFAULT 'CRIADO',
  ADD COLUMN criado_por    VARCHAR(64)  NULL;

CREATE TABLE IF NOT EXISTS simulacao.cenario_referencia (
  referencia_id  VARCHAR(64)  NOT NULL,
  nome           VARCHAR(100) NOT NULL,
  fotografia     JSON         NOT NULL,     -- topologia, estado e escalas lidos dos tópicos
  posicoes_lidas JSON         NOT NULL,     -- versão dos dados (RNF11)
  criada_em      DATETIME(3)  NOT NULL,
  PRIMARY KEY (referencia_id)
);
```

## Passos
1. Cria os ficheiros acima.
2. Atualiza `cmd/verificar-infra/main.go` para listar também o esquema `controlo`.
3. `make reset` (apaga os volumes!) e espera que os MySQL fiquem *healthy*.
4. Atualiza `INFRA.md`: secção "Esquemas" com a lista de tabelas por esquema e a nota sobre `make reset`.

## Verificação
```bash
make reset && sleep 40 && make verificar
# esperado: controlo 1, estado_virtual 4, topologia 5, alocacao 3, previsao 1, indicadores 6, leitura 4, simulacao 3
docker compose logs mysql-operacional | grep -i error    # sem erros dos scripts
docker compose exec mysql-operacional sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "INSERT INTO estado_virtual.ocupacao_parque (parque_id, ocupados, capacidade) VALUES (\"X\", 5, 2)"'
# esperado: erro 3819 (Check constraint 'ck_ocupacao_limites' is violated)
```
Cola no relatório a saída de `make verificar`.

## Não fazer
- Não edites `01`–`07`.
- Não dês ao utilizador `c9` permissões de DDL (CREATE, ALTER, DROP).
