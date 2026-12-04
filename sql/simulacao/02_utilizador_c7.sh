#!/bin/bash
# O C7 liga-se diretamente à sua instância de simulação (RNF10).
set -e
mysql -uroot -p"${MYSQL_ROOT_PASSWORD}" <<SQL
CREATE USER IF NOT EXISTS 'c7'@'%' IDENTIFIED BY '${C7_DB_PASSWORD}';
GRANT SELECT, INSERT, UPDATE, DELETE ON simulacao.* TO 'c7'@'%';
FLUSH PRIVILEGES;
SQL
