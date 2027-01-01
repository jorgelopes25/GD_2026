#!/usr/bin/env bash
# segredos_kafka.sh — põe no .env as palavras-passe do Kafka que faltarem (T38). Uma por utilizador, aleatória.
#
#   bash scripts/segredos_kafka.sh
#
# Só preenche as KAFKA_SENHA_* em falta, vazias ou com "mudar-isto". Não toca no resto do .env nem mostra valores.
# A lista de utilizadores é a das variáveis KAFKA_SENHA_* do .env.example.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -f .env ] || { echo "falta o .env: cp .env.example .env, e muda as palavras-passe" >&2; exit 1; }

novas=0
pasta=$(mktemp -d)              # fora do repositório; no fim o conteúdo passa para o .env
trap 'rm -rf "$pasta"' EXIT
cat .env > "$pasta/env"
[ -z "$(tail -c1 "$pasta/env")" ] || echo >> "$pasta/env"     # o .env pode não acabar em mudança de linha
for v in $(sed -n 's/^\(KAFKA_SENHA_[A-Z0-9_]*\)=.*/\1/p' .env.example); do
  atual=$(sed -n "s/^$v=//p" "$pasta/env" | tail -1)
  case "$atual" in ""|mudar-isto) ;; *) continue ;; esac
  grep -v "^$v=" "$pasta/env" > "$pasta/novo" || true
  echo "$v=$(openssl rand -hex 16)" >> "$pasta/novo"
  mv "$pasta/novo" "$pasta/env"
  novas=$((novas + 1))
done
if [ "$novas" -gt 0 ]; then
  cat "$pasta/env" > .env       # e não mv: mantém as permissões do .env, ou a ligação, se for uma
  echo ".env: $novas palavras-passe do Kafka criadas"
fi
