-- Pentágono TwinPark — instância MySQL de simulação (C7; RNF10, RNF11)
CREATE DATABASE IF NOT EXISTS simulacao CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS simulacao.cenario (            -- {O4.1.1.d}  [PRESSUPOSTO: colunas a definir]
  cenario_id   VARCHAR(64)  NOT NULL,
  nome         VARCHAR(100) NOT NULL,
  semente      BIGINT       NOT NULL,                    -- reprodutibilidade (RNF11)
  parametros   JSON         NOT NULL,
  criado_em    DATETIME(3)  NOT NULL,
  PRIMARY KEY (cenario_id)
);

CREATE TABLE IF NOT EXISTS simulacao.resultado (          -- {O4.2.1.d}
  resultado_id    BIGINT      NOT NULL AUTO_INCREMENT,
  cenario_id      VARCHAR(64) NOT NULL,
  posicoes_lidas  JSON        NOT NULL,                  -- offsets dos tópicos lidos (versão dos dados)
  resultados      JSON        NOT NULL,
  concluido_em    DATETIME(3) NOT NULL,
  PRIMARY KEY (resultado_id),
  CONSTRAINT fk_resultado_cenario FOREIGN KEY (cenario_id) REFERENCES simulacao.cenario (cenario_id)
);
