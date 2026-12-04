-- Dono: C2 Estado Virtual · {O1.1.1.d}, {O1.2.1.d} (Tabelas A1 e A3)

CREATE TABLE IF NOT EXISTS estado_virtual.evento_processado (
  evento_id    VARCHAR(64)  NOT NULL,
  fonte_id     VARCHAR(64)  NOT NULL,
  espaco_id    VARCHAR(64)  NOT NULL,
  viatura_id   VARCHAR(64)  NULL,                       -- sujeito ao RNF05 (privacidade)
  tipo_evento  ENUM('ENTRADA','SAIDA','OCUPACAO','LIBERTACAO') NOT NULL,
  estado       ENUM('OCUPADO','LIVRE','DESCONHECIDO') NULL,
  ts_evento    DATETIME(3)  NOT NULL,                   -- UTC
  recebido_em  DATETIME(3)  NOT NULL,                   -- UTC, atribuído pelo C1
  aplicado     BOOLEAN      NOT NULL DEFAULT FALSE,
  topico       VARCHAR(100) NOT NULL,
  particao     INT          NOT NULL,
  posicao      BIGINT       NOT NULL,
  PRIMARY KEY (evento_id),                              -- rejeita repetições (Anexo A.4)
  INDEX ix_espaco_ts (espaco_id, ts_evento)
);

CREATE TABLE IF NOT EXISTS estado_virtual.estado_espaco (
  espaco_id         VARCHAR(64) NOT NULL,
  estado_atual      ENUM('OCUPADO','LIVRE','DESCONHECIDO') NOT NULL DEFAULT 'DESCONHECIDO',
  ultimo_evento_id  VARCHAR(64) NULL,
  ultimo_evento_em  DATETIME(3) NULL,
  atualizado_em     DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (espaco_id)
);

CREATE TABLE IF NOT EXISTS estado_virtual.sincronizacao_fonte (   -- [PRESSUPOSTO] (Tabela A4)
  sync_id           BIGINT      NOT NULL AUTO_INCREMENT,
  fonte_id          VARCHAR(64) NOT NULL,
  espaco_id         VARCHAR(64) NOT NULL,
  ultimo_evento_em  DATETIME(3) NULL,
  sync_status       ENUM('SINCRONIZADO','DESATUALIZADO','INDISPONIVEL') NOT NULL DEFAULT 'INDISPONIVEL',
  PRIMARY KEY (sync_id),
  UNIQUE KEY uq_fonte_espaco (fonte_id, espaco_id)
);
