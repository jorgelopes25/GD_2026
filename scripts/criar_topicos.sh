#!/bin/bash
# Cria os tópicos da Tabela 28 com 2 partições (Anexo A.8). Pode correr várias vezes.
set -euo pipefail
BS="${BOOTSTRAP:-kafka:9092}"
KT=/opt/kafka/bin/kafka-topics.sh

criar() {   # criar <tópico> [configuração]
  if [ -n "${2:-}" ]; then
    "$KT" --bootstrap-server "$BS" --create --if-not-exists --topic "$1" \
      --partitions 2 --replication-factor 1 --config "$2"
  else
    "$KT" --bootstrap-server "$BS" --create --if-not-exists --topic "$1" \
      --partitions 2 --replication-factor 1
  fi
}

for t in eventos-validados anomalias escalas estado previsoes alocacoes alertas \
         confirmacoes-atuacao comandos-gestor respostas-gestor indicadores \
         simulacao-resultados pedidos-bd respostas-bd; do
  criar "$t"
done
# tópicos compactados: guardam o último valor de cada chave
criar configuracao cleanup.policy=compact
criar comandos-atuacao cleanup.policy=compact

echo "Tópicos existentes:"
"$KT" --bootstrap-server "$BS" --list
