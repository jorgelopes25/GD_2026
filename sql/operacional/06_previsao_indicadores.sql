-- Dono: C5 Previsão · {O1.3.d} Registo de Previsões  [PRESSUPOSTO: colunas a definir com o modelo]
CREATE TABLE IF NOT EXISTS previsao.registo_previsao (
  previsao_id    BIGINT      NOT NULL AUTO_INCREMENT,
  calculada_em   DATETIME(3) NOT NULL,
  horizonte_min  INT         NOT NULL,
  resultado      JSON        NOT NULL,
  PRIMARY KEY (previsao_id),
  INDEX ix_calculada (calculada_em)
);

-- Dono: C6 Gestão de Indicadores · registo das anomalias (RNF02, Tabela 16)
CREATE TABLE IF NOT EXISTS indicadores.anomalia_evento (
  anomalia_id       BIGINT       NOT NULL AUTO_INCREMENT,
  evento_id         VARCHAR(64)  NULL,
  payload_original  JSON         NULL,
  motivo            VARCHAR(255) NOT NULL,
  detetado_em       DATETIME(3)  NOT NULL,
  PRIMARY KEY (anomalia_id),
  INDEX ix_detetado (detetado_em)
);
