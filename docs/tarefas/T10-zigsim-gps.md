# T10 — Integração ZIG SIM (GPS)

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP+ | M | T11, T12, T21 | C1 | RNF02, RNF08, RNF12 |

## Objetivo
Receber posições GPS da app ZIG SIM (telemóvel) por UDP e convertê-las em eventos `ENTRADA`/`SAIDA` quando o telemóvel entra ou sai da área do terminal (*geofence*).

## Antes de começar
- **Captura primeiro um datagrama real.** Com o ZIG SIM configurado (Settings → Data destination: OTHER APP, Protocol: UDP, IP do Mac, porta 9001, formato JSON, sensor GPS ativo):
  ```bash
  nc -ul 9001 | head -c 2000
  ```
  Guarda um exemplo em `cmd/c1-aquisicao/testdata/zigsim_exemplo.json`. A estrutura esperada é parecida com
  `{"device":{"uuid":"...","name":"...","os":"ios"},"timestamp":"...","sensordata":{"gps":{"latitude":41.55,"longitude":-8.42}}}`,
  mas **confirma no datagrama real** e adapta o parser ao que recebeste. Se não tiveres um telemóvel com ZIG SIM, para e pede um exemplo ao humano.

## Ficheiros
```
cmd/c1-aquisicao/zigsim.go          receção UDP na PORTA_UDP_ZIGSIM e parser
cmd/c1-aquisicao/geofence.go        ponto em polígono + histerese
cmd/c1-aquisicao/zigsim_test.go, geofence_test.go
dados/geofence.json                 polígono do terminal (coordenadas a confirmar pela equipa)
```
E, na topologia (`dados/topologia_referencia.json`), uma fonte `GPS-01` do tipo `GPS`, `espaco_id: "ACESSO-N"`, `identificador_externo: "<uuid do telemóvel>"`.

## Especificação
- O parser extrai `uuid`, `timestamp` (se o formato do ZIG SIM não for RFC 3339, converte; se não der, usa `recebido_em`) e `latitude`/`longitude`.
- A fonte é encontrada no inventário (T12) pelo `identificador_externo == uuid`. Sem correspondência → anomalia `SENSOR_DESCONHECIDO`.
- `geofence.json`: `{"poligono": [[lat, lon], ...]}`; algoritmo *ray casting*. Valores iniciais: um retângulo à volta das coordenadas que a equipa indicar; põe um `TODO` visível e coordenadas de exemplo claramente fictícias.
- Histerese: só muda de "dentro" para "fora" (ou o contrário) depois de **3 posições consecutivas** do mesmo lado, para evitar oscilações.
- Mudança para dentro → `EventoFisico{tipo_evento: ENTRADA, fonte_id: GPS-01, espaco_id: <espaço da fonte>, evento_id: "GPS-01-<timestamp em ms>"}`; para fora → `SAIDA`.
- O evento gerado entra na **mesma cadeia de filtros** (validar → deduplicar → ordenar → publicar). Nada de atalhos.
- O C1 continua a não enviar nada para o telemóvel (RNF12).

## Testes
- Parser com o exemplo real de `testdata`.
- Ponto dentro/fora de um polígono conhecido; pontos na fronteira.
- Sequência dentro, fora, dentro, fora, fora, fora → um só `SAIDA`.

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -run 'Zig|Geofence' -v
# manual: com o C1 a correr, enviar o exemplo 3 vezes
for i in 1 2 3; do nc -u -w0 localhost 9001 < cmd/c1-aquisicao/testdata/zigsim_exemplo.json; done
bash scripts/kafka.sh ler eventos-validados | grep GPS-01
```
