-- Dono: C3 Topologia · {O2.3.1.d}, {O2.3.2.d}, {O2.3.3.d}, {O2.3.4.d}

CREATE TABLE IF NOT EXISTS topologia.espaco (
  espaco_id   VARCHAR(64)  NOT NULL,
  tipo        ENUM('CAIS','LUGAR','ACESSO') NOT NULL,
  designacao  VARCHAR(100) NULL,                        -- restantes atributos a definir
  versao      INT          NOT NULL DEFAULT 1,          -- versão do elemento (tópico configuracao)
  PRIMARY KEY (espaco_id)
);

CREATE TABLE IF NOT EXISTS topologia.fonte (            -- inventário de sensores e cancelas
  fonte_id    VARCHAR(64) NOT NULL,
  tipo_fonte  VARCHAR(30) NOT NULL,                     -- ex.: SENSOR_VAGA, CANCELA [a definir]
  espaco_id   VARCHAR(64) NOT NULL,
  ativa       BOOLEAN     NOT NULL DEFAULT TRUE,
  versao      INT         NOT NULL DEFAULT 1,
  PRIMARY KEY (fonte_id),
  CONSTRAINT fk_fonte_espaco FOREIGN KEY (espaco_id) REFERENCES topologia.espaco (espaco_id)
);

CREATE TABLE IF NOT EXISTS topologia.atuador (          -- só estes podem receber comandos (RNF12)
  atuador_id  VARCHAR(64)  NOT NULL,
  tipo        ENUM('SINALIZACAO') NOT NULL DEFAULT 'SINALIZACAO',
  espaco_id   VARCHAR(64)  NOT NULL,
  endereco    VARCHAR(255) NULL,                        -- [a definir com o fabricante]
  ativo       BOOLEAN      NOT NULL DEFAULT TRUE,
  versao      INT          NOT NULL DEFAULT 1,
  PRIMARY KEY (atuador_id),
  CONSTRAINT fk_atuador_espaco FOREIGN KEY (espaco_id) REFERENCES topologia.espaco (espaco_id)
);
