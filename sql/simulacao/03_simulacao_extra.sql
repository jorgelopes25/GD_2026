-- Dono: C7 Simulação · {O4.1.1.d} Cenários de Simulação e Versões, {O4.1.2.d} Cenários de Referência

ALTER TABLE simulacao.cenario                             -- C7 · O4.1.1.d
  ADD COLUMN versao        INT          NOT NULL DEFAULT 1,
  ADD COLUMN referencia_id VARCHAR(64)  NULL,
  ADD COLUMN estado        ENUM('CRIADO','EM_EXECUCAO','CONCLUIDO','FALHADO') NOT NULL DEFAULT 'CRIADO',
  ADD COLUMN criado_por    VARCHAR(64)  NULL;

CREATE TABLE IF NOT EXISTS simulacao.cenario_referencia (       -- C7 · O4.1.2.d Cenários de Referência
  referencia_id  VARCHAR(64)  NOT NULL,
  nome           VARCHAR(100) NOT NULL,
  fotografia     JSON         NOT NULL,     -- topologia, estado e escalas lidos dos tópicos
  posicoes_lidas JSON         NOT NULL,     -- versão dos dados (RNF11)
  criada_em      DATETIME(3)  NOT NULL,     -- UTC
  PRIMARY KEY (referencia_id)
);
