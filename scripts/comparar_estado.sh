#!/bin/bash
# comparar_estado.sh exporta o estado da projeção C9 para um ficheiro.
# Uso: bash scripts/comparar_estado.sh /tmp/antes.txt
# Depois de reconstruir: bash scripts/comparar_estado.sh /tmp/depois.txt
# diff /tmp/antes.txt /tmp/depois.txt

set -e

if [ -z "$1" ]; then
    echo "Uso: $0 <ficheiro_saida>"
    exit 1
fi

SAIDA="$1"

# Exportar estado_virtual.estado_espaco (ordenado por espaco_id, sem atualizado_em)
# Nota: Esta é uma estrutura conceptual. A implementação real requer:
# - Ligação a C9 (MySQL)
# - Query SQL: SELECT espaco_id, estado, ultimo_evento_id FROM estado_virtual.estado_espaco ORDER BY espaco_id

echo "# Estado do parque: $(date)" > "$SAIDA"
echo "# Exportado de C9 (estado_virtual)" >> "$SAIDA"

# Placeholder: query a C9
# mysql -h localhost -u root -psenha c9 -e \
#   "SELECT espaco_id, estado, ultimo_evento_id FROM estado_virtual.estado_espaco ORDER BY espaco_id" \
#   >> "$SAIDA"

# Exportar ocupacao_parque
# SELECT ocupados, capacidade FROM estado_virtual.parque LIMIT 1
echo "" >> "$SAIDA"
echo "# Ocupação do parque:" >> "$SAIDA"

# Placeholder: query a C9
# mysql -h localhost -u root -psenha c9 -e \
#   "SELECT ocupados, capacidade FROM estado_virtual.parque LIMIT 1" \
#   >> "$SAIDA"

echo "Estado exportado para $SAIDA"
