#!/bin/bash
# ACL do Kafka por serviço (T38). O broker recusa tudo o que não estiver aqui (allow.everyone.if.no.acl.found=false).
#
#   bash scripts/criar_acls.sh             # põe as ACL do broker iguais à tabela (cria as que faltam, retira as outras)
#   bash scripts/criar_acls.sh --listar    # mostra as ACL em vigor
#
# Corre no kafka-init em cada arranque. No Mac, executa-se a si próprio dentro do contentor do Kafka.
set -euo pipefail

if [ ! -x /opt/kafka/bin/kafka-acls.sh ]; then
  exec docker compose exec -T kafka bash -s -- "$@" < "$0"
fi
BS="${BOOTSTRAP:-127.0.0.1:9091}"
KA=/opt/kafka/bin/kafka-acls.sh

# Secção 4 de docs/tarefas/00-CONTEXTO-AGENTE.md. O grupo é um prefixo: c4-alocacao cobre c4-alocacao-comandos.
# "-" no grupo: o serviço lê sem grupo de consumidores. Read e Write já incluem Describe.
tabela() { cat <<'FIM'
# serviço              | publica                                                    | subscreve                                                                                                          | grupo
c0-gateway             | comandos-gestor pedidos-bd                                  | configuracao estado previsoes alocacoes alertas indicadores simulacao-resultados respostas-gestor respostas-bd      | -
c1-aquisicao           | eventos-validados anomalias escalas                         | configuracao                                                                                                       | -
c2-estado-virtual      | estado anomalias pedidos-bd                                 | configuracao eventos-validados respostas-bd                                                                        | -
c3-topologia           | configuracao respostas-gestor pedidos-bd                    | comandos-gestor respostas-bd                                                                                       | c3-topologia
c4-alocacao            | alocacoes comandos-atuacao respostas-gestor pedidos-bd      | configuracao estado escalas confirmacoes-atuacao comandos-gestor respostas-bd                                      | c4-alocacao
c5-previsao            | previsoes pedidos-bd                                        | configuracao estado escalas respostas-bd                                                                           | -
c6-gestao-indicadores  | indicadores alertas respostas-gestor pedidos-bd             | configuracao estado eventos-validados alocacoes anomalias previsoes escalas comandos-gestor respostas-bd           | c6-
c7-simulacao           | simulacao-resultados respostas-gestor                       | configuracao estado escalas comandos-gestor                                                                        | c7-simulacao
c8-atuacao             | confirmacoes-atuacao                                        | configuracao comandos-atuacao                                                                                      | c8-atuacao
c9-acesso-dados        | respostas-bd                                                | pedidos-bd                                                                                                         | c9-acesso-dados
FIM
}

# As duas funções escrevem uma ACL por linha, no mesmo formato: utilizador operação tipo padrão nome
desejadas() {
  tabela | awk -F'|' '!/^#/ {
    gsub(/ /, "", $1); gsub(/ /, "", $4)
    n = split($2, w, " "); for (i = 1; i <= n; i++) print $1, "WRITE", "TOPIC", "LITERAL", w[i]
    n = split($3, r, " "); for (i = 1; i <= n; i++) print $1, "READ", "TOPIC", "LITERAL", r[i]
    if ($4 != "-") print $1, "READ", "GROUP", "PREFIXED", $4
  }' | sort
}
atuais() {
  local bruto
  bruto=$("$KA" --bootstrap-server "$BS" --list < /dev/null)
  echo "$bruto" | awk '
    /resourceType=/ { match($0, /resourceType=[A-Z_]+/); tipo = substr($0, RSTART + 13, RLENGTH - 13)
                      match($0, /name=[^,]+/);           nome = substr($0, RSTART + 5, RLENGTH - 5)
                      match($0, /patternType=[A-Z]+/);   padrao = substr($0, RSTART + 12, RLENGTH - 12) }
    /principal=/    { match($0, /principal=User:[^,]+/); u = substr($0, RSTART + 15, RLENGTH - 15)
                      match($0, /operation=[A-Z_]+/);    op = substr($0, RSTART + 10, RLENGTH - 10)
                      print u, op, tipo, padrao, nome }' | sort
}

listar() {
  printf '%-22s %-6s %-6s %-9s %s\n' UTILIZADOR OPER. TIPO MODO NOMES
  awk '{ k = sprintf("%-22s %-6s %-6s %-9s", $1, $2, $3, $4); if (!(k in n)) o[++c] = k; n[k] = n[k] " " $5 }
       END { for (i = 1; i <= c; i++) print o[i] n[o[i]] }'
}

# aplicar --add|--remove: lê ACL da entrada e junta num só comando as que só diferem no nome (cada comando é uma JVM).
aplicar() {
  local acao=$1 u op tipo padrao nomes args n falhou=0 pids=()
  while read -r u op tipo padrao nomes; do
    args=(); for n in $nomes; do args+=("--$(echo "$tipo" | tr 'A-Z' 'a-z')" "$n"); done
    "$KA" --bootstrap-server "$BS" "$acao" --force --allow-principal "User:$u" --operation "$op" \
      --resource-pattern-type "$(echo "$padrao" | tr 'A-Z' 'a-z')" "${args[@]}" < /dev/null > /dev/null & pids+=($!)
    if [ ${#pids[@]} -ge 4 ]; then for n in "${pids[@]}"; do wait "$n" || falhou=1; done; pids=(); fi
  done < <(awk '{ k = $1 " " $2 " " $3 " " $4; n[k] = n[k] " " $5 } END { for (k in n) print k n[k] }')
  if [ ${#pids[@]} -gt 0 ]; then for n in "${pids[@]}"; do wait "$n" || falhou=1; done; fi
  return $falhou
}

case "${1:-}" in
  --listar) existentes=$(atuais); echo "$existentes" | listar; exit 0 ;;
  "") ;;
  *) echo "uso: bash scripts/criar_acls.sh [--listar]" >&2; exit 2 ;;
esac

# Só se mexe no que mudou, e cria-se antes de retirar: um serviço a trabalhar nunca fica sem uma ACL que tinha.
existentes=$(atuais)
faltam=$(comm -23 <(desejadas) <(echo "$existentes"))
sobram=$(comm -13 <(desejadas) <(echo "$existentes") | sed '/^$/d')
[ -z "$faltam" ] || echo "$faltam" | aplicar --add
[ -z "$sobram" ] || echo "$sobram" | aplicar --remove
finais=$(atuais)
if [ "$finais" != "$(desejadas)" ]; then
  echo "as ACL do broker não ficaram iguais à tabela:" >&2
  diff <(desejadas) <(echo "$finais") >&2 || true
  exit 1
fi
echo "ACL do Kafka: $(echo "$finais" | wc -l | tr -d ' ') em vigor ($(echo "$faltam" | sed '/^$/d' | wc -l | tr -d ' ') criadas, $(echo "$sobram" | sed '/^$/d' | wc -l | tr -d ' ') retiradas)"
