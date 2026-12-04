-- Dono: C0 Gateway · modelo de leitura (secção 7.6). Começa pelas projeções do primeiro fluxo;
-- as restantes (previsões, alocações, indicadores, alertas, pedidos) acrescentam-se depois.

CREATE TABLE IF NOT EXISTS leitura.estado_espaco (
  espaco_id         VARCHAR(64) NOT NULL,
  estado            ENUM('OCUPADO','LIVRE','DESCONHECIDO') NOT NULL,
  ultimo_evento_em  DATETIME(3) NULL,
  sync_status       ENUM('SINCRONIZADO','DESATUALIZADO','INDISPONIVEL') NOT NULL,
  PRIMARY KEY (espaco_id)
);

CREATE TABLE IF NOT EXISTS leitura.posicao_topico (      -- última mensagem aplicada por partição
  topico    VARCHAR(100) NOT NULL,
  particao  INT          NOT NULL,
  posicao   BIGINT       NOT NULL,
  PRIMARY KEY (topico, particao)
);
