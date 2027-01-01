#!/bin/bash
# Cria os utilizadores SCRAM-SHA-512 do Kafka: o admin e um por serviço (T38). Corre no kafka-init, em cada arranque.
# Repetir é seguro: volta a gravar a palavra-passe que está no .env. Mudar uma palavra-passe é mudar o .env e
# recriar os contentores (docker compose up -d).
set -euo pipefail
BS="${BOOTSTRAP:-127.0.0.1:9091}"
KC=/opt/kafka/bin/kafka-configs.sh
UTILIZADORES="admin c0-gateway c1-aquisicao c2-estado-virtual c3-topologia c4-alocacao c5-previsao
              c6-gestao-indicadores c7-simulacao c8-atuacao c9-acesso-dados"

variavel() { echo "KAFKA_SENHA_$(echo "$1" | tr 'a-z-' 'A-Z_')"; }     # c1-aquisicao → KAFKA_SENHA_C1_AQUISICAO

# Primeiro valida tudo: ou se criam todos os utilizadores, ou nenhum.
erro=0
for u in $UTILIZADORES; do
  v=$(variavel "$u")
  case "${!v:-}" in
    ""|mudar-isto) echo "$v por definir no .env" >&2; erro=1 ;;
    *[!A-Za-z0-9._-]*) echo "$v só pode ter letras, algarismos, ponto, hífen e _" >&2; erro=1 ;;
  esac
done
if [ $erro = 1 ]; then
  echo "corre no Mac: bash scripts/segredos_kafka.sh, e depois docker compose up -d" >&2
  exit 1
fi

pasta=$(mktemp -d)
trap 'rm -rf "$pasta"' EXIT
criar() {     # a palavra-passe vai num ficheiro, para não aparecer na lista de processos
  local v; v=$(variavel "$1")
  # Sem os [ ] que a opção --add-config pede: num ficheiro, o kafka-configs toma-os como parte do valor.
  (umask 077; echo "SCRAM-SHA-512=password=${!v}" > "$pasta/$1")
  "$KC" --bootstrap-server "$BS" --alter --entity-type users --entity-name "$1" --add-config-file "$pasta/$1" 2>&1 \
    | sed 's/password=.*/password=(oculta)/'     # se falhar, o kafka-configs mostra o valor na mensagem de erro
}

# Cada comando arranca uma JVM (cerca de 1,5 s): correm em grupos de 4.
pids=()
esperar() { local p; for p in "${pids[@]}"; do wait "$p" || erro=1; done; pids=(); }
for u in $UTILIZADORES; do
  criar "$u" & pids+=($!)
  [ ${#pids[@]} -lt 4 ] || esperar
done
[ ${#pids[@]} -eq 0 ] || esperar
[ $erro = 0 ] || { echo "nem todos os utilizadores foram criados" >&2; exit 1; }
echo "Utilizadores do Kafka: $(echo $UTILIZADORES)"
