#!/bin/bash
# Cria os tópicos da Tabela 28 com 2 partições (Anexo A.8). Pode correr várias vezes.
set -euo pipefail
BS="${BOOTSTRAP:-127.0.0.1:9091}"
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

# Retenção (T06). kafka-configs --alter é idempotente: funciona também em tópicos que já existem.
KC=/opt/kafka/bin/kafka-configs.sh
configurar() {   # configurar <tópico> <configuração>
  "$KC" --bootstrap-server "$BS" --alter --entity-type topics --entity-name "$1" --add-config "$2"
}
# eventos-validados é o registo de eventos do event sourcing: guarda-se para sempre (RNF02)
configurar eventos-validados retention.ms=-1,retention.bytes=-1
configurar escalas           retention.ms=2592000000   # 30 dias
configurar anomalias         retention.ms=2592000000   # 30 dias
configurar estado            retention.ms=1209600000   # 14 dias

echo "Retenção configurada:"
for t in eventos-validados escalas anomalias estado; do
  "$KC" --bootstrap-server "$BS" --describe --entity-type topics --entity-name "$t"
done

echo "Tópicos existentes:"
"$KT" --bootstrap-server "$BS" --list
