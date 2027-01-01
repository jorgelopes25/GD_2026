# Modelo de previsão de lotação dos cais (C5)

O C5 prevê quantos cais vão estar ocupados daqui a 15, 30 e 60 minutos e assinala o risco de saturação. É um modelo propositadamente simples, que cabe numa linha e se explica ao Gestor sem estatística. Um modelo treinado com o histórico fica para depois do MVP.

Código: `cmd/c5-previsao/modelo.go` (função pura `Prever`), com os testes em `modelo_test.go`.

## Entradas

| Entrada | De onde vem |
|---|---|
| Capacidade: n.º de cais com `estado_operacional = ATIVO` | tópico `configuracao` (C3) |
| Cais ocupados agora | tópico `estado` (C2), último `estado_espaco` de cada cais ativo |
| Escalas: chegada e partida previstas de cada serviço | tópico `escalas` (C1), última versão de cada `servico_id` |
| Serviços presentes (opcional) | atribuições `EM_CURSO` do C4; ainda não ligado (ver limitações) |

Os cais em `MANUTENCAO` ou `FECHADO` não contam para a capacidade nem para a ocupação. Os lugares de ligeiros e os acessos ficam de fora.

## Fórmula

Para cada horizonte *h*, com o intervalo ]agora, agora + *h*]:

```
prevista = ocupados_agora + chegadas − partidas      limitada a [0, capacidade]
taxa     = prevista / capacidade                       (4 casas decimais)
risco    = taxa ≥ LIMIAR_SATURACAO                     (0.9 por omissão)
```

- **chegadas**: serviços que ainda não estão no terminal e cuja chegada prevista cai no intervalo.
- **partidas**: serviços presentes cuja partida prevista cai no intervalo, mais os que chegam *e* partem dentro do intervalo. Estes últimos entram e saem, por isso não ficam a ocupar.
- **presente**: se o C5 souber as atribuições `EM_CURSO`, é presente quem lá estiver. Sem essa informação (o caso atual), o C5 assume que a escala se cumpre: é presente quem tem `chegada ≤ agora < partida`.

Os pontos saem por horizonte crescente. Sem cais ativos não há previsão.

### Exemplo (o mesmo do teste `TestPreverExemploAMao`)

O terminal tem 12 cais, dos quais 5 estão ocupados. Nos próximos 15 minutos chegam 4 serviços e partem 2 dos presentes. A previsão é 5 + 4 − 2 = **7 cais (58 %)**, sem risco. Se chegassem 12, o resultado seria 15, limitado a **12 (100 %)**, e com risco.

## Quando corre

A cada `PERIODO_PREVISAO` (60 s; 30 s no Compose para a demonstração) e logo no arranque. O cálculo corre numa goroutine própria, sobre uma cópia da memória, e por isso não atrasa o consumo dos tópicos (RNF01). Cada ciclo:

1. grava a previsão no registo histórico (`previsao.gravar`, em `previsao.registo_previsao`);
2. publica-a em `previsoes`, com a chave `TIPO:CAIS`.

Se a gravação no C9 falhar, a previsão é publicada na mesma. A publicação é o que o painel e os alertas usam; o registo é só histórico, e a falha fica no log e na métrica `falhas_gravacao_previsao`.

Configuração: `HORIZONTES` (`15m,30m,60m`, em minutos inteiros), `LIMIAR_SATURACAO` (`0.9`, em ]0, 1]).

## Hipóteses e limitações

- **Não prevê atrasos.** Um serviço que chega atrasado está, para o modelo, já presente, ou então já não conta como chegada (a chegada prevista passou). Um serviço que parte atrasado continua a contar como partida na hora prevista. As previsões tendem, por isso, a ser otimistas quando há atrasos.
- **Sem atribuições `EM_CURSO`**, as partidas vêm da escala e não do que está de facto no terminal. Isto pode subtrair partidas de serviços que nunca chegaram. O limite inferior de zero impede valores negativos, mas não corrige o erro. Quando o C4 existir (T26), o C5 pode consumir `alocacoes` e preencher `Presentes`, sem mudar o modelo.
- **Ocupações sem escala** (viaturas fora de serviço, manobras) entram na ocupação atual, mas não se prevê quando saem.
- **Um cais desatualizado ou indisponível** conta com o último estado válido (Tabela 4.5).
- **Escalas canceladas**: o tópico `escalas` não tem um registo de remoção. Um serviço retirado da escala continua a contar até à hora de partida prevista.
- **Arranque**: em vez de `alocacao.listar_escalas` (que só existe quando o C4 gravar as escalas), o C5 relê o tópico `escalas` desde o início. A retenção é de 30 dias, e fica a última versão de cada serviço. As escalas cuja partida passou há mais de 24 h saem da memória.
