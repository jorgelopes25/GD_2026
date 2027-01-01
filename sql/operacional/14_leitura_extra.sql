-- Dono: C0 Gateway · modelo de leitura (projeções), utilizadores, sessões e auditoria de comandos (RNF04).
-- leitura.posicao_topico (07) mantém-se: é usada pelo C9 em leitura.aplicar_projecoes e leitura.carregar (T17).

-- leitura.estado_espaco (07) é substituída pela projeção genérica abaixo.
DROP TABLE IF EXISTS leitura.estado_espaco;

CREATE TABLE IF NOT EXISTS leitura.projecao (                   -- C0 · projeção genérica de leitura
  tipo          VARCHAR(30)  NOT NULL,   -- ESPACO | PARQUE | ATRIBUICAO | ALERTA | PREVISAO | INDICADOR | SIMULACAO | CONFIGURACAO
  chave         VARCHAR(120) NOT NULL,
  dados         JSON         NOT NULL,
  atualizado_em DATETIME(3)  NOT NULL,     -- UTC
  PRIMARY KEY (tipo, chave)
);

CREATE TABLE IF NOT EXISTS leitura.utilizador (                 -- C0 · O utilizadores da aplicação do Gestor (RNF04)
  utilizador         VARCHAR(64)  NOT NULL,
  hash_palavra_passe VARCHAR(100) NOT NULL,       -- bcrypt
  papel              ENUM('GESTOR','CONSULTA') NOT NULL,
  ativo              BOOLEAN      NOT NULL DEFAULT TRUE,
  criado_em          DATETIME(3)  NOT NULL,      -- UTC
  PRIMARY KEY (utilizador)
);

CREATE TABLE IF NOT EXISTS leitura.sessao (                     -- C0 · sessões (RNF04)
  token_hash       CHAR(64)    NOT NULL,           -- SHA-256 hex do token; o token nunca é guardado
  utilizador       VARCHAR(64) NOT NULL,
  criada_em        DATETIME(3) NOT NULL,           -- UTC
  ultimo_acesso_em DATETIME(3) NOT NULL,           -- UTC
  expira_em        DATETIME(3) NOT NULL,           -- UTC
  terminada        BOOLEAN     NOT NULL DEFAULT FALSE,
  PRIMARY KEY (token_hash),
  INDEX ix_expira (expira_em),
  CONSTRAINT fk_sessao_utilizador FOREIGN KEY (utilizador) REFERENCES leitura.utilizador (utilizador)
);

CREATE TABLE IF NOT EXISTS leitura.auditoria_comando (          -- C0 · RNF04: quem fez cada alteração
  auditoria_id  BIGINT       NOT NULL AUTO_INCREMENT,
  correlacao_id VARCHAR(64)  NOT NULL,
  utilizador    VARCHAR(64)  NOT NULL,
  comando       VARCHAR(100) NOT NULL,
  parametros    JSON         NOT NULL,
  sucesso       BOOLEAN      NULL,
  erro          VARCHAR(500) NULL,
  em            DATETIME(3)  NOT NULL,            -- UTC
  PRIMARY KEY (auditoria_id),
  INDEX ix_utilizador (utilizador, em)
);
