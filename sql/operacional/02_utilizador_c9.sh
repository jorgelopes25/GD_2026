#!/bin/bash
# Só o C9 (Acesso a Dados) se liga à instância operacional (secção 7.6).
set -e
mysql -uroot -p"${MYSQL_ROOT_PASSWORD}" <<SQL
CREATE USER IF NOT EXISTS 'c9'@'%' IDENTIFIED BY '${C9_DB_PASSWORD}';
GRANT SELECT, INSERT, UPDATE, DELETE ON estado_virtual.* TO 'c9'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON topologia.*      TO 'c9'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON alocacao.*       TO 'c9'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON previsao.*       TO 'c9'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON indicadores.*    TO 'c9'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON leitura.*        TO 'c9'@'%';
FLUSH PRIVILEGES;
SQL
