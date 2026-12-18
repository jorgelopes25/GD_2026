-- Dono: C2 Estado Virtual · {O1.2.1.d} Ocupação do Parque

CREATE TABLE IF NOT EXISTS estado_virtual.ocupacao_parque (  -- C2 · O1.2.1.d
  parque_id        VARCHAR(64) NOT NULL,
  ocupados         INT         NOT NULL DEFAULT 0,
  capacidade       INT         NOT NULL,
  ultimo_evento_id VARCHAR(64) NULL,
  ultimo_evento_em DATETIME(3) NULL,                          -- UTC
  atualizado_em    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (parque_id),
  CONSTRAINT ck_ocupacao_limites CHECK (ocupados >= 0 AND ocupados <= capacidade)   -- RNF06 na própria BD
);
