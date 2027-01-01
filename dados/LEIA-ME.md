# Dados de referência — Pentágono TwinPark

**Dados fictícios inspirados num terminal de autocarros. Não correspondem ao CCTB real.** Os nomes, os identificadores e as capacidades foram inventados para o protótipo.

| Ficheiro | Conteúdo | Quem lê |
|---|---|---|
| `topologia_referencia.json` | 12 cais, 40 lugares, 2 acessos, 55 fontes (sensores, cancelas e um GPS), 12 atuadores de sinalização | C3 Topologia, simulador |
| `escala_exemplo.csv` | Um dia com 180 serviços (6h às 23h), com picos às 8h e às 18h | simulador, previsão, testes de carga |

O cenário de demonstração está em `../cenarios/demo.json`. Os três ficheiros usam os mesmos identificadores. A validação está em `internal/dadosref` e corre nos testes.

## Topologia

- **Cais** `CAIS01`–`CAIS12`: `CAIS01`–`CAIS04` com 15 m (norte), `CAIS05`–`CAIS08` com 13 m (norte), `CAIS09`–`CAIS10` com 19 m (sul), `CAIS11`–`CAIS12` com 9 m (sul).
- **Lugares** `LUG001`–`LUG040`: 15 m, sem articulados, excepto `LUG031`–`LUG040`, com 19 m e todos os tipos.
- **Acessos** `ACESSO-N` e `ACESSO-S`, com as cancelas `CANCELA-N` e `CANCELA-S`.
- **Sensores** `SENSOR-<espaço>` para cada cais e lugar.
- **GPS** `GPS-01`, no `ACESSO-N`. O `identificador_externo` é o `uuid` que a app ZIG SIM envia (`device.uuid`).
- **Atuadores** `SINAL-CAIS01`–`SINAL-CAIS12`. São do tipo `SINALIZACAO`, os únicos que podem receber comandos (RNF12).

## Escala

Cabeçalho: `servico_id,viatura_id,tipo_viatura,comprimento_m,espaco_preferido,chegada_offset,partida_offset`.

`chegada_offset` e `partida_offset` são durações Go relativas ao início do dia (`7h05m`). `viatura_id` e `espaco_preferido` podem estar vazios. O espaço preferido aceita sempre o tipo de viatura e o comprimento da linha.

A escala foi gerada com uma semente fixa (7), por isso é reprodutível.
