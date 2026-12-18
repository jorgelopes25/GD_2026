-- Dono: C3 Topologia · {O2.4.1.d} Configuração e Restrições dos Cais, {O2.4.2.d} Lugares,
-- {O2.4.3.d} Rede de Circulação Interna, {O2.4.4.d} Inventário de Sensores e Cancelas (numeração do M2, decisão D8)

ALTER TABLE topologia.espaco                              -- O2.4.1.d / O2.4.2.d: atributos do cais e do lugar
  ADD COLUMN zona               VARCHAR(30)   NULL AFTER designacao,
  ADD COLUMN capacidade         INT           NOT NULL DEFAULT 1 AFTER zona,
  ADD COLUMN comprimento_max_m  DECIMAL(5,2)  NULL AFTER capacidade,
  ADD COLUMN tipos_viatura      JSON          NULL AFTER comprimento_max_m,   -- ex.: ["URBANO","ARTICULADO"]
  ADD COLUMN estado_operacional ENUM('ATIVO','MANUTENCAO','FECHADO') NOT NULL DEFAULT 'ATIVO' AFTER tipos_viatura,
  ADD CONSTRAINT ck_espaco_capacidade CHECK (capacidade > 0);

ALTER TABLE topologia.fonte                               -- O2.4.4.d: inventário de sensores e cancelas
  ADD COLUMN identificador_externo VARCHAR(128) NULL AFTER espaco_id,       -- ex.: UUID do telemóvel ZIG SIM
  ADD UNIQUE KEY uq_fonte_identificador (identificador_externo);

CREATE TABLE IF NOT EXISTS topologia.parque (             -- C3 · O2.4.1.d (parque como um todo)
  parque_id           VARCHAR(64)  NOT NULL,
  designacao          VARCHAR(100) NOT NULL,
  capacidade_viaturas INT          NOT NULL,
  versao              INT          NOT NULL DEFAULT 1,
  PRIMARY KEY (parque_id),
  CONSTRAINT ck_parque_capacidade CHECK (capacidade_viaturas > 0)
);

CREATE TABLE IF NOT EXISTS topologia.via (                -- C3 · O2.4.3.d Rede de Circulação Interna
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
