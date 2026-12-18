-- Dono: C9 Acesso a Dados · registo de pedidos processados (idempotência do protocolo pedido/resposta, T16)
CREATE DATABASE IF NOT EXISTS controlo CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS controlo.pedido_processado (   -- C9 · pedido_bd já aplicado; devolve a mesma resposta se o pedido se repetir
  pedido_id     VARCHAR(64)  NOT NULL,
  origem        VARCHAR(64)  NOT NULL,
  operacao      VARCHAR(100) NOT NULL,
  resposta      JSON         NOT NULL,       -- devolvida outra vez se o pedido se repetir
  processado_em DATETIME(3)  NOT NULL,       -- UTC
  PRIMARY KEY (pedido_id),
  INDEX ix_processado (processado_em)        -- limpeza periódica (> 24 h)
);
