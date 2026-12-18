-- Dono: C4 Alocação · {O2.1.2.d} Registo de Atribuições e Realocações (Sabedoria)

CREATE TABLE IF NOT EXISTS alocacao.escala (               -- C4 · escalas recebidas do Sistema de Escalas (tópico escalas)
  servico_id       VARCHAR(64)  NOT NULL,
  viatura_id       VARCHAR(64)  NULL,               -- RNF05: dado sensível da viatura
  tipo_viatura     ENUM('MINI','URBANO','INTERURBANO','ARTICULADO','TURISMO') NOT NULL,
  comprimento_m    DECIMAL(5,2) NOT NULL,
  espaco_preferido VARCHAR(64)  NULL,
  chegada_prevista DATETIME(3)  NOT NULL,           -- UTC
  partida_prevista DATETIME(3)  NOT NULL,           -- UTC
  recebida_em      DATETIME(3)  NOT NULL,           -- UTC
  PRIMARY KEY (servico_id),
  INDEX ix_chegada (chegada_prevista),
  CONSTRAINT ck_escala_periodo CHECK (partida_prevista > chegada_prevista)
);

CREATE TABLE IF NOT EXISTS alocacao.atribuicao (          -- C4 · O2.1.2.d Registo de Atribuições e Realocações (Sabedoria)
  atribuicao_id   VARCHAR(64)  NOT NULL,
  servico_id      VARCHAR(64)  NOT NULL,
  espaco_id       VARCHAR(64)  NOT NULL,
  inicio_previsto DATETIME(3)  NOT NULL,            -- UTC
  fim_previsto    DATETIME(3)  NOT NULL,            -- UTC
  estado          ENUM('PROPOSTA','ATIVA','EM_CURSO','TERMINADA','REALOCADA','CANCELADA') NOT NULL,
  motivo          VARCHAR(255) NULL,
  substitui_id    VARCHAR(64)  NULL,
  ocupado_desde   DATETIME(3)  NULL,                -- UTC
  decidido_por    VARCHAR(64)  NOT NULL,            -- 'SISTEMA' ou o utilizador
  decidido_em     DATETIME(3)  NOT NULL,            -- UTC
  criada_em       DATETIME(3)  NOT NULL,            -- UTC
  atualizada_em   DATETIME(3)  NOT NULL,            -- UTC
  PRIMARY KEY (atribuicao_id),
  INDEX ix_espaco_periodo (espaco_id, inicio_previsto, fim_previsto),
  INDEX ix_servico (servico_id),
  INDEX ix_estado (estado),
  CONSTRAINT fk_atribuicao_escala FOREIGN KEY (servico_id) REFERENCES alocacao.escala (servico_id)
);
