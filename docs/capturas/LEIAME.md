# Capturas de ecrã

## T25 (aplicação web do Gestor), 2026-12-28

Tiradas com o Chrome headless sobre a stack local (C9, C3, C1, C2, C5, C6, simulador e C0 com `SEM_AUTENTICACAO=1`).

- `t25-mapa.png`, `t25-mapa-detalhe.png`, `t25-alocacoes.png`, `t25-alertas.png` e `t25-indicadores.png` têm, além dos dados reais, um estado de demonstração injetado só no browser: atribuições de S009, S011 e S012, a proposta S011 → CAIS04, três alertas, três indicadores e a previsão de LUGAR. Nessa altura ainda não existiam o C4 (T26 e T27) nem as regras de alertas do C6 (T31 e T32). Nada disto foi escrito no Kafka nem na base de dados.
- `t25-alocacoes.png` mostra o erro de **Confirmar** sem o C4 a correr: 504, "o serviço não respondeu a tempo".
- `t25-mapa-manutencao.png` mostra o CAIS12 e o LUG014 em manutenção.
- `t25-topologia.png` e `t25-anomalias.png` são dados reais: a topologia vem do C3 e as anomalias do C6.
- `t25-simulacao.png` mostra a aba preparada para a T35. Sem o C7, a lista de cenários indica que o serviço não está disponível.
- `t25-condutor.png` mostra o ecrã do condutor de S011, que ainda não tem atribuição.
- `t25-login.png` mostra o ecrã de login, com `/api/eu` a responder 401 por intercepção no browser.

## T29
- `t29-paineis.png`: página do emulador do gateway (`http://localhost:8095/`) durante o cenário demo, depois de o Gestor confirmar a realocação: SINAL-CAIS04 ATRIBUIDO S011 e SINAL-CAIS03 OCUPADO (o S010 ainda lá está).

## T39 (guião da demonstração), 2026-12-30
`t39-passo*.png`: ensaio completo do cenário demo com o Chrome headless, num sistema preparado com `scripts/demo.sh`. Nada foi injetado no browser. O número é o do passo em [`docs/demo.md`](../demo.md).
