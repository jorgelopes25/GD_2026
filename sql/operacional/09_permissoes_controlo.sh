#!/bin/bash
# Só o C9 (Acesso a Dados) escreve no esquema controlo. Sem DDL: o c9 não cria nem altera tabelas.
set -e
mysql -uroot -p"${MYSQL_ROOT_PASSWORD}" <<SQL
GRANT SELECT, INSERT, UPDATE, DELETE ON controlo.* TO 'c9'@'%';
FLUSH PRIVILEGES;
SQL
