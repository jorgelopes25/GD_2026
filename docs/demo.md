# Guião da demonstração

Demonstração do Pentágono TwinPark em 15 minutos, em tempo real. **Todos os dados são fictícios.** O cenário é o [`cenarios/demo.json`](../cenarios/demo.json): um autocarro não sai do CAIS03 à hora prevista, há outro a chegar para o mesmo cais, e o gémeo deteta o conflito e propõe uma alternativa.

Os minutos contam a partir do arranque do simulador (minuto 0) e podem variar cerca de 30 s.

## 1. Preparação (antes da apresentação)

1. Abre o Docker Desktop, liga o computador à corrente e impede-o de adormecer. Se adormecer, a simulação para.
2. Na raiz do repositório:

   ```bash
   bash scripts/demo.sh
   ```

   **Apaga os dados anteriores** do Kafka e do MySQL deste projeto e, se existirem, pede confirmação. Demora cerca de 1 minuto com as imagens já construídas; a primeira vez demorou 6 minutos. Corre-o com antecedência.
3. Abre estes separadores:

   | Separador | Endereço |
   |---|---|
   | Mapa | `http://localhost:8080/#mapa` (utilizador `gestor`; a palavra-passe é `GESTOR_PALAVRA_PASSE`, no `.env`) |
   | Alertas | `http://localhost:8080/#alertas` |
   | Condutor | `http://localhost:8080/condutor.html?servico=S011` (não pede login) |
   | Painéis | `http://localhost:8095` |

4. Deixa um terminal aberto na raiz do repositório, para os passos 1 e 8.

Começa pouco depois de o script acabar. Sem simulador não há sensores a comunicar: passados 5 minutos, todos ficam indisponíveis e geram alertas, que se resolvem sozinhos depois do minuto 0. Os alertas dos dois acessos (ACESSO-N e ACESSO-S) só passam quando lá entra ou sai a primeira viatura, até ao minuto 7. A sessão expira ao fim de 15 minutos sem uso, por isso faz login perto da hora.

## 2. Resumo

| Minuto | Passo | Onde | Ação |
|---|---|---|---|
| 0 | 1. Arranque do mundo físico | terminal | arrancar o simulador |
| 1 a 4 | 2. Mapa em tempo real | Mapa | — |
| 1 a 4 | 3. O S010 ocupa o CAIS03 | Mapa, Condutor | — |
| 4 | 4. Conflito, alerta e proposta | Alertas, Alocações | — |
| 5 | 5. Decisão do Gestor | Alocações, Condutor, Painéis | **Confirmar** |
| 6 | 6. Dados errados | Anomalias | filtrar |
| 7 | 7. Sensor calado | Mapa | abrir o LUG007 |
| 9:45 | 8. Falha e recuperação | terminal, Mapa | parar e arrancar o C2 |
| 12 | Fecho | Indicadores | — |

## 3. Passo a passo

### Passo 1 — Arranque do mundo físico (minuto 0)

**Fazer:**

```bash
docker compose --profile teste up -d --no-deps simulador
```

**Dizer:** «O simulador faz de terminal físico. Envia o que os sensores e as cancelas enviariam e serve a escala horária. São os *dados*, o primeiro nível do DIKW, e a mesma semente gera sempre a mesma sequência (RNF11).»

**Ver:** o minuto 0 é quando o comando acaba. Em cerca de 15 segundos, os cais com serviço previsto ficam azuis, com o serviço e a hora.

### Passo 2 — O mapa em tempo real (minutos 1 a 4)

**Fazer:** nada. Fica no **Mapa**.

**Dizer:** «Cada evento é validado e aplicado ao estado virtual: os dados passam a *informação*. O estado distingue-se pela cor, pelo ícone e pelo texto (RNF07), e a página atualiza-se sozinha (RNF01).»

**Ver:** cais e lugares a mudar entre livre, atribuído e ocupado. Os mosaicos mudam 2 a 3 segundos depois do evento, porque o C1 espera 2 segundos para pôr os eventos por ordem.

![Mapa ao minuto 2:30](capturas/t39-passo2-mapa.png)

### Passo 3 — O S010 ocupa o CAIS03 (minutos 1 a 4)

**Fazer:** aponta para o **CAIS03** e mostra o separador **Condutor**.

**Dizer:** «O S010 chegou ao CAIS03 e devia sair ao minuto 4. O S011 tem o mesmo cais e chega ao minuto 8, quatro minutos depois.»

**Ver:** CAIS03 «Ocupado», com S010, a partir do minuto 1. No ecrã do condutor, «Serviço S011 → CAIS03».

### Passo 4 — Conflito, alerta e proposta (por volta do minuto 4)

**Fazer:** abre **Alertas** e depois **Alocações**.

**Dizer:** «A reserva acabou e o autocarro continua lá. O sistema cruza o estado com a escala, conclui que há um conflito e procura um cais compatível: isto já é *conhecimento*. Propõe, mas não decide.»

**Ver:** em Alertas, «Conflito no CAIS03», crítico. Em Alocações, a proposta do S011, de CAIS03 para **CAIS04**. No mapa, o CAIS03 fica com contorno e «⚠». Nos Painéis, SINAL-CAIS03 passa a ALERTA.

![Alerta de conflito](capturas/t39-passo4-alerta.png)
![Proposta de realocação](capturas/t39-passo4-proposta.png)

### Passo 5 — O Gestor decide (minuto 5)

**Fazer:** em **Alocações**, carrega em **Confirmar**. Tem de ser antes do minuto 8, a hora de chegada do S011. Mostra depois o **Condutor** e os **Painéis**.

**Dizer:** «A decisão é humana e fica registada com o utilizador (RNF04): é o nível da *sabedoria*. O pedido de sinalização vai para um emulador e a ação no mundo físico é simulada: nenhum equipamento real recebe comandos (RNF12).»

**Ver:** a proposta desaparece e o S011 fica no CAIS04, decidido por `gestor`. Em até 10 segundos, o condutor vê «Serviço S011 → CAIS04». SINAL-CAIS04 passa a ATRIBUIDO, S011. O alerta resolve-se.

![Ecrã do condutor depois da confirmação](capturas/t39-passo5-condutor.png)
![Painéis depois da confirmação](capturas/t39-passo5-paineis.png)

### Passo 6 — Dados errados não mudam o estado (minuto 6)

**Fazer:** abre **Anomalias** e carrega em **Filtrar**. Escolhe depois o motivo «duplicado» e, a seguir, «fora de sequencia». Por fim, escolhe «sensor desconhecido».

**Dizer:** «O simulador injeta de propósito duplicados, eventos fora de ordem, inválidos e de um sensor que não existe. Nenhum altera o estado, e todos ficam registados com o motivo (RNF02).»

**Ver:** cerca de 50 anomalias, quase metade delas duplicados, e uma do `SENSOR-FANTASMA`, o sensor que não existe. Pelo minuto 5 surge também o alerta «Muitas anomalias na última hora», que é esperado.

![Anomalias](capturas/t39-passo6-anomalias.png)

### Passo 7 — Um sensor deixa de comunicar (minuto 7)

**Fazer:** no **Mapa**, aponta para o **LUG007** e carrega nele para ver o detalhe.

**Dizer:** «Este sensor calou-se ao minuto 3. O gémeo guarda o último estado válido, mas avisa que já não é de confiança (RNF03).»

**Ver:** LUG007 tracejado, com «sem dados há N min», a partir do minuto 4:30. Pelo minuto 8, gera o alerta «Sensor indisponível no LUG007».

![Detalhe do LUG007](capturas/t39-passo7-lug007.png)

### Passo 8 — Falha e recuperação (minuto 9:45)

**Fazer:** no terminal, com o **Mapa** à vista:

```bash
docker compose stop c2-estado-virtual
```

Logo a seguir, sem esperar:

```bash
docker compose start c2-estado-virtual
```

O `start` demora cerca de 35 segundos, porque o Compose volta a verificar os tópicos do Kafka. É o tempo de paragem que se quer mostrar.

**Dizer:** «Parámos o componente que mantém o estado. Os sensores continuam a enviar e o Kafka guarda tudo. Quando volta, retoma onde ficou, sem perder nem repetir eventos (RNF03, RNF06).»

**Ver:** com o C2 parado, o mapa continua aberto, mas não muda. O S026 chega ao **CAIS08** ao minuto 10 e o mosaico continua azul, «S026 às …». Poucos segundos depois de o comando acabar, o CAIS08 passa a «Ocupado», sem recarregar a página.

![Mapa com o C2 parado](capturas/t39-passo8-c2-parado.png)
![Mapa depois da recuperação](capturas/t39-passo8-c2-recuperado.png)

### Fecho (minuto 12)

**Fazer:** se houver tempo, mostra **Indicadores**. O simulador para sozinho ao minuto 15. Alguns minutos depois surgem alertas de sensores e escalas indisponíveis, o que é correto: deixou de haver mundo físico.

No fim da apresentação, este comando para tudo e mantém os dados:

```bash
docker compose --profile teste down
```

A aba **Simulação** já funciona (T35), mas não faz parte do guião nem foi ensaiada com ele. Se a mostrares, fá-lo no fim: tira uma fotografia, cria um cenário sem alterações e outro com um cais fechado, executa os dois e compara.

## 4. Se algo correr mal

| Sintoma | Causa provável | O que ver ou fazer |
|---|---|---|
| `demo.sh` diz que um serviço não ficou *healthy* | o serviço não arranca | `make logs-<serviço>`, por exemplo `make logs-c2-estado-virtual` |
| `port is already allocated` | outro programa ou projeto Docker usa a porta | `docker ps` ou `lsof -nP -iTCP:8080 -sTCP:LISTEN` |
| Login recusado | palavra-passe errada, ou 5 falhas seguidas (bloqueia 15 min) | ver `GESTOR_PALAVRA_PASSE` no `.env`; `make logs-c0-gateway` |
| A página volta ao login | sessão expirada (15 min sem uso) | entrar outra vez; não se perde nada |
| O mapa não muda | o simulador não arrancou, ou o C1 ou o C2 estão parados | `docker compose --profile teste ps`; `make logs-simulador` |
| «a religar…» no topo da página | perdeu-se a ligação ao C0 | espera uns segundos; `make logs-c0-gateway` |
| O estado chega atrasado | um consumidor ficou para trás | `bash scripts/kafka.sh atraso` |
| Alerta «Sensor indisponível no ACESSO-S» no início | ainda não passou nenhuma viatura nesse acesso | nada: resolve-se até ao minuto 7 |
| Todos os lugares «sem dados» | o simulador está parado há mais de 90 s | arrancá-lo; resolve-se em menos de 1 min |
| Não há proposta depois do minuto 5 | não há escalas, ou o C4 está parado | `make logs-c4-alocacao`; `bash scripts/kafka.sh ler escalas` |
| **Confirmar** dá erro «já não pode ser confirmada» | a proposta caducou ou já foi decidida | recomeçar a demonstração |
| Os painéis não mudam | sinalização desligada: o stack não foi preparado com `demo.sh` | `make logs-c8-atuacao`; correr `bash scripts/demo.sh` |

**Recomeçar do zero:** `bash scripts/demo.sh` e, no fim, o passo 1. Não basta reiniciar o simulador, porque ficam as atribuições e os alertas da execução anterior.

## 5. Plano B

**O vídeo ainda não está gravado.** Grava uma execução completa deste guião e põe aqui a ligação: _(por preencher pela equipa)_.

Até lá, a alternativa são as capturas `t39-*` em [`docs/capturas/`](capturas/), pela ordem dos passos.

## 6. Verificação e problemas conhecidos

Ensaio de 2026-12-30, do princípio ao fim, num projeto Compose separado, preparado com o `demo.sh`. Os cliques foram feitos por um script no Chrome.

| Passo | Resultado | Medido |
|---|---|---|
| Preparação | verificado | todos os serviços *healthy* em 360 s, com a primeira construção das imagens |
| 1. Arranque | verificado | atribuições visíveis aos 0:12 |
| 2. Mapa | verificado | captura aos 2:30 |
| 3. S010 no CAIS03 | verificado | ocupado à 1:03; condutor do S011 em CAIS03 |
| 4. Conflito | verificado | alerta e proposta do CAIS04 aos 4:10 |
| 5. Decisão | verificado | confirmado aos 4:58; painéis aos 5:00; condutor aos 5:06 |
| 6. Anomalias | verificado | 54 anomalias aos 5:09; ver a nota |
| 7. LUG007 | verificado | desatualizado aos 4:35; alerta aos 8:02 |
| 8. Recuperação do C2 | verificado | parado aos 9:42; de volta aos 11:06; CAIS08 ocupado aos 11:08 |

**Nota sobre o passo 6.** No ensaio completo, o evento do `SENSOR-FANTASMA` foi recusado como `TIMESTAMP_FUTURO`, porque o simulador (T08) o enviava 11 segundos adiantado. No fim do cenário, o simulador também falhava a gravar o resumo e recomeçava a demonstração. As duas falhas foram corrigidas e verificadas a seguir com o cenário encurtado para 2m30s: a anomalia passou a `SENSOR_DESCONHECIDO`, e o simulador gravou o resumo e parou sem reiniciar. O cenário de 15 minutos não foi repetido por inteiro depois das correções.

**Limitação conhecida.** O «sem dados há N min» conta a partir da última mudança de estado, e não do último sinal do sensor. Por isso, o LUG007 pode mostrar mais minutos do que os que passaram desde que se calou (T20, T24).
