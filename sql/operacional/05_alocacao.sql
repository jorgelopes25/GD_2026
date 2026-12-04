-- Dono: C4 Alocação · {O2.1.3.d} Registo de Comandos e Confirmações de Sinalização (Tabelas A3 e A5)

CREATE TABLE IF NOT EXISTS alocacao.comando_sinalizacao (
  comando_id       VARCHAR(100) NOT NULL,               -- derivado de atuador_id e versao
  atuador_id       VARCHAR(64)  NOT NULL,
  estado_desejado  ENUM('LIVRE','ATRIBUIDO','OCUPADO','ALERTA') NOT NULL,
  versao           BIGINT       NOT NULL,
  causa_tipo       ENUM('ATRIBUICAO','ALERTA') NOT NULL,
  causa_ref        VARCHAR(100) NULL,
  emitido_em       DATETIME(3)  NOT NULL,
  validade_s       INT          NOT NULL,               -- [PRESSUPOSTO: valor a definir]
  ambiente         ENUM('OPERACAO') NOT NULL DEFAULT 'OPERACAO',
  estado           ENUM('PENDENTE','CONFIRMADO','FALHADO','EXPIRADO','RECUSADO') NOT NULL DEFAULT 'PENDENTE',
  tentativas       INT          NOT NULL DEFAULT 0,
  confirmado_em    DATETIME(3)  NULL,
  estado_lido      ENUM('LIVRE','ATRIBUIDO','OCUPADO','ALERTA') NULL,
  latencia_ms      INT          NULL,
  publicado_em     DATETIME(3)  NULL,                   -- preenchido depois de publicar em comandos-atuacao
  PRIMARY KEY (comando_id),
  UNIQUE KEY uq_atuador_versao (atuador_id, versao),
  INDEX ix_pendentes (estado, publicado_em)             -- republicação ao arrancar
);
