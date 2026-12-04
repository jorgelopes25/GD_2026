#!/bin/bash
# Atalhos para o Kafka a correr no Docker. Uso:
#   bash scripts/kafka.sh topicos                 # lista os tópicos e as partições
#   bash scripts/kafka.sh atraso                  # atraso (lag) de todos os grupos de consumidores
#   bash scripts/kafka.sh particoes <tópico> <n>  # aumenta as partições (seguir o procedimento do Anexo A.8)
#   bash scripts/kafka.sh ler <tópico>            # mostra as mensagens de um tópico desde o início
set -euo pipefail
K="docker compose exec kafka /opt/kafka/bin"
case "${1:-}" in
  topicos)   $K/kafka-topics.sh --bootstrap-server localhost:9092 --describe ;;
  atraso)    $K/kafka-consumer-groups.sh --bootstrap-server localhost:9092 --describe --all-groups ;;
  particoes) $K/kafka-topics.sh --bootstrap-server localhost:9092 --alter --topic "$2" --partitions "$3" ;;
  ler)       $K/kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic "$2" --from-beginning \
               --property print.key=true ;;
  *) sed -n '2,6p' "$0" ;;
esac
