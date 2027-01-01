#!/usr/bin/env bash
# comparar_estado.sh — exporta a projeção do estado (estado_virtual) para comparar antes e depois de reconstruir.
#
#   bash scripts/comparar_estado.sh /tmp/antes.txt                 # exporta
#   bash scripts/comparar_estado.sh /tmp/antes.txt /tmp/depois.txt # compara (diff; sai com 0 se idênticos)
#
# Exporta estado_espaco (ordenado por espaco_id, sem atualizado_em) e ocupacao_parque (sem atualizado_em).
# Lê o MySQL operacional dentro do contentor, com a palavra-passe de root que o próprio contentor já tem;
# nada é passado na linha de comandos do anfitrião.
set -euo pipefail

if [ $# -eq 2 ]; then
  if diff -u "$1" "$2"; then
    echo "idêntico" >&2
  else
    echo "DIFERENTE" >&2
    exit 1
  fi
  exit 0
fi
if [ $# -ne 1 ]; then
  echo "uso: $0 <ficheiro> | $0 <antes> <depois>" >&2
  exit 2
fi

cd "$(dirname "$0")/.."
SAIDA="$1"
CONSULTA="
SELECT 'espaco', espaco_id, estado_atual, IFNULL(ultimo_evento_id,'NULL'), IFNULL(ultimo_evento_em,'NULL')
  FROM estado_virtual.estado_espaco ORDER BY espaco_id;
SELECT 'parque', parque_id, ocupados, capacidade, IFNULL(ultimo_evento_id,'NULL'), IFNULL(ultimo_evento_em,'NULL')
  FROM estado_virtual.ocupacao_parque ORDER BY parque_id;"

docker compose exec -T mysql-operacional \
  sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -uroot -N -B' <<<"$CONSULTA" 2>/dev/null >"$SAIDA"

echo "estado exportado para $SAIDA: $(grep -c '^espaco' "$SAIDA") espaços, $(grep -c '^parque' "$SAIDA") parque(s)" >&2
