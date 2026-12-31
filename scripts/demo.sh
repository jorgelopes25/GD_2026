#!/usr/bin/env bash
# demo.sh — prepara a demonstração (T39). O guião está em docs/demo.md.
#
#   bash scripts/demo.sh         # pede confirmação se houver dados de uma execução anterior
#   bash scripts/demo.sh --sim   # não pergunta
#
# ATENÇÃO: apaga os volumes do projeto (Kafka e MySQL), para a demonstração partir de um estado limpo.
# Não arranca o simulador: esse é o primeiro passo da demonstração.
set -euo pipefail
cd "$(dirname "$0")/.."

confirmado=0
case "${1:-}" in
  "") ;;
  --sim) confirmado=1 ;;
  *) echo "uso: bash scripts/demo.sh [--sim]" >&2; exit 2 ;;
esac

docker info >/dev/null 2>&1 || { echo "o Docker não responde: abre o Docker Desktop e tenta outra vez" >&2; exit 1; }

# Sem .env, cria-se a partir do exemplo com uma palavra-passe do Gestor aleatória (o C0 recusa "mudar-isto").
if [ ! -f .env ]; then
  sed "s/^GESTOR_PALAVRA_PASSE=.*/GESTOR_PALAVRA_PASSE=demo-$(openssl rand -hex 6)/" .env.example > .env
  echo ".env criado a partir do .env.example"
fi
if grep -Eq '^GESTOR_PALAVRA_PASSE=(mudar-isto)?$' .env; then
  echo "define GESTOR_PALAVRA_PASSE no .env: o C0 recusa uma palavra-passe vazia ou \"mudar-isto\"" >&2
  exit 1
fi

bash scripts/segredos_kafka.sh      # palavras-passe do Kafka que ainda não estejam no .env (T38)
export COMPOSE_FILE="${COMPOSE_FILE:-compose.yaml:scripts/compose.demo.yaml}"
compose() { docker compose --profile teste "$@"; }

if [ "$confirmado" = 0 ] && [ -n "$(compose ps -aq)" ]; then
  read -r -p "Isto apaga os dados atuais do Kafka e do MySQL deste projeto. Continuar? [s/N] " resposta || resposta=""
  case "$resposta" in s|S|sim|SIM) ;; *) echo "cancelado, nada foi apagado"; exit 1 ;; esac
fi

inicio=$(date +%s)
# Primeiro as imagens (com a do simulador, para o minuto 0 ser imediato): se a construção falhar, nada se perdeu.
compose build
compose down -v --remove-orphans
docker compose up -d
docker compose up -d --no-deps emulador-gateway

# Espera própria em vez de `up --wait`: o C2 reinicia no arranque até o C3 publicar a topologia.
echo "à espera que todos os serviços fiquem healthy (máx. 240 s)…"
limite=$(( $(date +%s) + 240 ))
while :; do
  pendentes=$(compose ps -a --format '{{.Service}} {{.State}} {{.Health}}' \
    | awk '$1 != "kafka-init" && $3 != "healthy" {print $1}' | sort -u | tr '\n' ' ')
  [ -z "$pendentes" ] && break
  if [ "$(date +%s)" -ge "$limite" ]; then
    echo "não ficaram healthy: $pendentes" >&2
    echo "ver os logs: make logs-<serviço>" >&2
    exit 1
  fi
  sleep 3
done

utilizador=$(sed -n 's/^GESTOR_UTILIZADOR=//p' .env)
cat <<FIM

Pronto em $(( $(date +%s) - inicio )) s. O simulador está parado.

  Gestor      http://localhost:8080
  Condutor    http://localhost:8080/condutor.html?servico=S011
  Painéis     http://localhost:8095
  Utilizador  ${utilizador:-gestor}
  Palavra-passe: GESTOR_PALAVRA_PASSE, no ficheiro .env

Minuto 0:  docker compose --profile teste up -d --no-deps simulador
Guião:     docs/demo.md
FIM
