#!/bin/bash
# Prepara o Kafka e termina (contentor kafka-init): tópicos, utilizadores e ACL. Pode correr várias vezes.
# As três partes não dependem umas das outras (uma ACL pode existir antes do tópico), por isso correm ao mesmo tempo.
# Os serviços só arrancam se este script acabar bem.
set -uo pipefail
cd "$(dirname "$0")"
partes="criar_topicos criar_utilizadores_kafka criar_acls"
pids=()
for p in $partes; do bash "$p.sh" & pids+=($!); done
falhou=0; i=0
for p in $partes; do
  wait "${pids[$i]}" || { echo "FALHOU: scripts/$p.sh" >&2; falhou=1; }
  i=$((i + 1))
done
exit $falhou
