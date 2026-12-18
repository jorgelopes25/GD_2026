-- Dono: C6 Gestão de Indicadores · {O3.1.2.d} Repositório de Indicadores, {O3.2.1.d} Regras de Alerta e Versões,
-- {O3.2.3.d} Registo de Alertas Emitidos, {O3.3.3.d} Ficheiros de Exportação, {O3.3.4.d} Registo de Auditoria de Exportações

ALTER TABLE indicadores.anomalia_evento                   -- C6 · RNF02: anomalias com origem e fonte (T33)
  ADD COLUMN anomalia_uid VARCHAR(64) NULL AFTER anomalia_id,
  ADD COLUMN fonte_id     VARCHAR(64) NULL AFTER evento_id,
  ADD COLUMN espaco_id    VARCHAR(64) NULL AFTER fonte_id,
  ADD COLUMN origem       VARCHAR(30) NULL AFTER espaco_id,
  ADD UNIQUE KEY uq_anomalia_uid (anomalia_uid),
  ADD INDEX ix_fonte (fonte_id, detetado_em);

CREATE TABLE IF NOT EXISTS indicadores.indicador_utilizacao (   -- C6 · O3.1.2.d Repositório de Indicadores
  indicador_id   BIGINT        NOT NULL AUTO_INCREMENT,
  nome           VARCHAR(60)   NOT NULL,
  ambito         VARCHAR(80)   NOT NULL,     -- TERMINAL | TIPO:CAIS | ZONA:NORTE | ESPACO:CAIS03 | FONTE:SENSOR-X
  valor          DECIMAL(14,4) NOT NULL,
  unidade        VARCHAR(20)   NOT NULL,
  periodo_inicio DATETIME(3)   NOT NULL,     -- UTC
  periodo_fim    DATETIME(3)   NOT NULL,     -- UTC
  calculado_em   DATETIME(3)   NOT NULL,     -- UTC
  PRIMARY KEY (indicador_id),
  UNIQUE KEY uq_indicador (nome, ambito, periodo_fim)
);

CREATE TABLE IF NOT EXISTS indicadores.regra_alerta (           -- C6 · O3.2.1.d Regras de Alerta e Versões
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
  criada_em   DATETIME(3)   NOT NULL,        -- UTC
  PRIMARY KEY (regra_id, versao)
);

CREATE TABLE IF NOT EXISTS indicadores.alerta_emitido (         -- C6 · O3.2.3.d Registo de Alertas Emitidos
  alerta_id       VARCHAR(64)  NOT NULL,
  regra_id        VARCHAR(64)  NOT NULL,
  regra_versao    INT          NOT NULL,
  severidade      ENUM('INFO','AVISO','CRITICO') NOT NULL,
  referencia      VARCHAR(100) NOT NULL,       -- ex.: ESPACO:CAIS03
  titulo          VARCHAR(150) NOT NULL,
  descricao       VARCHAR(500) NOT NULL,
  estado          ENUM('ATIVO','RECONHECIDO','RESOLVIDO') NOT NULL,
  emitido_em      DATETIME(3)  NOT NULL,       -- UTC
  reconhecido_por VARCHAR(64)  NULL,
  reconhecido_em  DATETIME(3)  NULL,           -- UTC
  resolvido_em    DATETIME(3)  NULL,           -- UTC
  PRIMARY KEY (alerta_id),
  INDEX ix_estado (estado, emitido_em),
  INDEX ix_regra_ref (regra_id, referencia, estado)
);

CREATE TABLE IF NOT EXISTS indicadores.exportacao (             -- C6 · O3.3.3.d Gestor de Exportações / Ficheiros de Exportação
  exportacao_id VARCHAR(64)  NOT NULL,
  tipo          ENUM('MOVIMENTOS','INDICADORES','ANOMALIAS') NOT NULL,
  formato       ENUM('CSV','JSON') NOT NULL,
  desde         DATETIME(3)  NOT NULL,         -- UTC
  ate           DATETIME(3)  NOT NULL,         -- UTC
  ficheiro      VARCHAR(255) NOT NULL,
  linhas        INT          NOT NULL,
  pedida_por    VARCHAR(64)  NOT NULL,
  criada_em     DATETIME(3)  NOT NULL,         -- UTC
  PRIMARY KEY (exportacao_id)
);

CREATE TABLE IF NOT EXISTS indicadores.auditoria_exportacao (   -- C6 · O3.3.4.d Registo de Auditoria de Exportações (RNF04)
  auditoria_id  BIGINT      NOT NULL AUTO_INCREMENT,
  exportacao_id VARCHAR(64) NOT NULL,
  acao          ENUM('CRIADA','DESCARREGADA') NOT NULL,
  utilizador    VARCHAR(64) NOT NULL,
  em            DATETIME(3) NOT NULL,          -- UTC
  PRIMARY KEY (auditoria_id),
  CONSTRAINT fk_auditoria_exportacao FOREIGN KEY (exportacao_id) REFERENCES indicadores.exportacao (exportacao_id)
);
