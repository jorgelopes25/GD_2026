#!/usr/bin/env bash
# test_integracao.sh — testes de integração ponta a ponta (T36).
#
#   bash scripts/test_integracao.sh                    # ou: make test-integracao
#   bash scripts/test_integracao.sh -run TestDemo -v   # argumentos a mais vão para o go test
#   MANTER=1 bash scripts/test_integracao.sh           # não apaga o Compose no fim (para investigar)
#
# ATENÇÃO: começa e acaba com `docker compose down -v`, que apaga os volumes do projeto pentagono-twinpark
# (Kafka e MySQL). Os testes precisam de partir de um estado limpo.
#
# Levanta o sistema sem o simulador (os testes enviam os próprios eventos; o TestDemo arranca o simulador quando
# precisa), espera que todos os serviços estejam healthy (máx. 180 s) e corre go test -tags=integracao.
# Se falhar, guarda os logs do Compose em teste/integracao/saida/compose.log (a CI publica-os como artefacto).
set -euo pipefail
cd "$(dirname "$0")/.."

# Sem .env (CI, worktree nova), cria-se a partir do exemplo com uma palavra-passe do Gestor aleatória: o C0 recusa
# arrancar com "mudar-isto". Um .env que já exista não é alterado.
if [ ! -f .env ]; then
  sed "s/^GESTOR_PALAVRA_PASSE=.*/GESTOR_PALAVRA_PASSE=teste-$(openssl rand -hex 12)/" .env.example > .env
  echo ".env criado a partir do .env.example (palavra-passe do Gestor aleatória)" >&2
fi
if grep -q '^GESTOR_PALAVRA_PASSE=mudar-isto$' .env; then
  echo "o .env tem GESTOR_PALAVRA_PASSE=mudar-isto, que o C0 recusa: muda-a antes de correr os testes" >&2
  exit 1
fi
bash scripts/segredos_kafka.sh      # palavras-passe do Kafka que ainda não estejam no .env (T38)
export COMPOSE_FILE=compose.yaml:teste/integracao/compose.teste.yaml
SAIDA=teste/integracao/saida
mkdir -p "$SAIDA"
rm -f "$SAIDA/compose.log"

guardar_logs() {
  docker compose --profile teste ps -a || true
  docker compose --profile teste logs --no-color --timestamps > "$SAIDA/compose.log" 2>&1 || true
  echo "logs do Compose em $SAIDA/compose.log" >&2
}

# esperar_healthy: espera até todos os contentores em execução estarem healthy (máx. 180 s). Tolera reinícios no
# arranque (o C2 sai e volta a arrancar até o C3 publicar a topologia), ao contrário de `up --wait`.
esperar_healthy() {
  local limite=$(( $(date +%s) + 180 )) pendentes
  while :; do
    pendentes=$(docker compose --profile teste ps --format '{{.Service}} {{.Health}}' | awk '$2 != "healthy" {print $1}' | sort -u | tr '\n' ' ')
    [ -z "$pendentes" ] && return 0
    if [ "$(date +%s)" -ge "$limite" ]; then
      echo "por ficar healthy ao fim de 180 s: $pendentes" >&2
      return 1
    fi
    sleep 3
  done
}

inicio=$(date +%s)
docker compose --profile teste down -v --remove-orphans

# Os serviços de produção e o emulador do gateway, que o C8 usa. O simulador só é construído aqui; o TestDemo arranca-o.
docker compose up -d --build
docker compose up -d --build --no-deps emulador-gateway
if ! esperar_healthy; then
  echo "os serviços não ficaram healthy em 180 s" >&2
  guardar_logs
  [ "${MANTER:-0}" = 1 ] || docker compose --profile teste down -v
  exit 1
fi
docker compose build simulador
echo "Compose pronto em $(( $(date +%s) - inicio )) s" >&2

# No macOS, caffeinate impede o Mac de adormecer a meio (a VM do Docker parava e os relógios desalinhavam-se).
acordado=""
command -v caffeinate >/dev/null 2>&1 && acordado="caffeinate -i"
set +e
$acordado go test -tags=integracao -count=1 -timeout 25m ./teste/integracao/... "$@"
status=$?
set -e

[ $status -eq 0 ] || guardar_logs
[ "${MANTER:-0}" = 1 ] || docker compose --profile teste down -v
echo "testes de integração: $([ $status -eq 0 ] && echo PASSARAM || echo FALHARAM) em $(( $(date +%s) - inicio )) s" >&2
exit $status
