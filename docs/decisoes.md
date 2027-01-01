# Decisões de arquitetura — Pentágono TwinPark

Este ficheiro regista as divergências entre o relatório M2 (`M2_GD_CRAFT`, PDF) e o repositório, com opções, recomendação e consequências. **As decisões são da equipa.** Cada entrada foi preparada por um agente (tarefa T01) para uma reunião curta. Estão todas aceites (D1 a D14).

## Formato e estados

Cada entrada tem sete campos: estado, contexto, opções, recomendação, consequências, RNF afetados e decisão (quem decidiu e quando).

| Estado | Significado |
|---|---|
| `PROPOSTA` | Recomendação preparada, ainda sem decisão da equipa. |
| `ACEITE` | A equipa aceitou a opção recomendada ou outra, e registou quem e quando. |
| `REJEITADA` | A equipa recusou a proposta e não a substitui por outra. |
| `SUBSTITUÍDA` | Uma decisão posterior passou a valer no lugar desta (indicar qual). |

Enquanto uma decisão estiver `PROPOSTA`, vale o que está na secção "Pressupostos assumidos até à decisão" no fim deste ficheiro.

---

## D1 — Componentes C8 e C9 fora do desenho do M2
**Estado:** ACEITE
**Contexto:** O relatório M2 agrupa os 42 objetos do 4SRS em oito componentes, C0 a C7 (secção 7.5, Tabela 27). O repositório tem dez componentes, C0 a C9, mais o emulador do gateway de sinalização. O C8 Atuação (`c8-atuacao`) e o C9 Acesso a Dados (`c9-acesso-dados`) não têm objetos 4SRS atribuídos nem linhas nas Tabelas 27 e 30. Ficheiros de referência: `compose.yaml`, `cmd/c8-atuacao/`, `cmd/c9-acesso-dados/`.
**Opções:**
- A) Manter C8 e C9 e acrescentar as linhas às Tabelas 27 e 30 do relatório — o código e a documentação ficam alinhados; é preciso atribuir objetos 4SRS a dois componentes novos. Prós: nenhum código muda. Contras: mais trabalho documental.
- B) Remover C8 e C9 e voltar ao desenho de oito componentes — o relatório fica como está. Prós: menos documentação a alterar. Contras: obriga a reescrever a implementação (o C9 é o único acesso à base de dados, D5) e a retirar o C8 (D2).
**Recomendação:** Opção A. O C9 resolve um problema real (só um componente tem credenciais da base operacional) e o C8 é a única forma de sinalização prevista (D2). Acrescentar as duas linhas às Tabelas 27 e 30 é trabalho de escrita, não de código. Ver também D5 e D2.
**Consequências:** Tabelas 27 e 30 do relatório (T40); `compose.yaml` e `cmd/c8-atuacao`, `cmd/c9-acesso-dados` (T16, T29); estrutura de componentes do diagrama de implementação (T40).
**RNF afetados:** RNF09 (rastreabilidade com a arquitetura lógica).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D2 — RNF12 e o componente C8 Atuação
**Estado:** ACEITE
**Contexto:** O RNF12 "Ausência de atuação física" está definido no M1 e repetido no M2 (Tabela 11, secção 7.4.8): «O sistema não envia comandos a cancelas, barreiras ou outros equipamentos». A secção 4.6 do M2 diz que a atuação «não contempla o envio de comandos físicos». O repositório tem a tabela `topologia.atuador` com `tipo = 'SINALIZACAO'` (`sql/operacional/04_topologia.sql`), o tópico `comandos-atuacao` (`scripts/criar_topicos.sh`) e o componente C8 que envia comandos a painéis de sinalização através do emulador do gateway. Isto contradiz a formulação atual do RNF12.
**Opções:**
- A) Reformular o RNF12 para "O sistema não envia comandos a cancelas, barreiras ou sensores. Só pode enviar estados a atuadores de sinalização (`SINALIZACAO`) registados na topologia." — mantém a sinalização, que é útil para o Gestor e para o cenário de realocação (`CAIS04`). Prós: fica coerente com o código. Contras: o RNF12 deixa de ser absoluto, e é preciso justificar a exceção no relatório.
- B) Retirar o C8, a tabela `atuador`, o tópico `comandos-atuacao` e o emulador — o RNF12 fica como está. Prós: a restrição é total e simples de defender. Contras: perde-se a ligação a painéis de sinalização, que é MVP+; é preciso remover código e SQL já planeado.
**Recomendação:** Opção A, com garantia em três sítios: ENUM `SINALIZACAO` na base de dados (`topologia.atuador`), verificação no C8 antes de cada envio (T29) e ACL do Kafka que só deixa o C4 escrever em `comandos-atuacao` e o C8 ler (T38). O C8 é MVP+, por isso a opção B continua possível sem bloquear o MVP. A equipa deve decidir se a reformulação passa pelo relatório antes da entrega.
**Consequências:** Secções 4.6, 6.3, 7.4.8 e 7.8 do relatório (T40), sem mudar o texto do RNF12. Ligar painéis reais obriga a rever o RNF12 primeiro. As três garantias da opção A já estão implementadas e mantêm-se; `topologia.atuador`, `alocacao.comando_sinalizacao` (T05, T28); `c8-atuacao` e `emulador-gateway` (T29); ACL (T38).
**RNF afetados:** RNF12.
**Decidido por / em:** Equipa, 2027-01-01. Nem A nem B: o RNF12 mantém a redação atual e a arquitetura não muda. O C8 envia o pedido de atuação ao gateway, que é um emulador, e a ação no mundo físico é simulada. Nenhum equipamento físico recebe comandos.

---

## D3 — Tópicos de eventos entre componentes
**Estado:** ACEITE
**Contexto:** A Tabela 28 do M2 lista oito tópicos. O repositório (`scripts/criar_topicos.sh`) cria dezasseis: além dos oito do relatório, acrescenta `comandos-gestor`, `respostas-gestor`, `pedidos-bd`, `respostas-bd`, `indicadores`, `simulacao-resultados`, `comandos-atuacao` e `confirmacoes-atuacao`. Os tópicos novos são necessários para D4 (comandos do Gestor), D5 (acesso a dados por pedido/resposta) e D2 (atuação com confirmação). A ordem dos tópicos e as chaves de partição não estão definidas no M2.
**Opções:**
- A) Adotar os dezasseis tópicos e publicar o contrato em `docs/contratos.md` (T03), que substitui a Tabela 28 — uma fonte de verdade para mensagens e chaves. Prós: cada tópico tem dono, chave e tipo de mensagem. Contras: a Tabela 28 do relatório tem de ser reescrita.
- B) Manter oito tópicos e encaminhar os comandos do Gestor, os pedidos à base de dados e a atuação por outros meios (por exemplo REST) — mantém o relatório. Prós: menos tópicos. Contras: quebra o padrão orientado a eventos, e o C7 e o C0 passariam a ter acoplamento direto.
**Recomendação:** Opção A. Os tópicos extra não mudam o padrão principal (eventos sobre Kafka), apenas tornam explícitas as interações que o M2 deixou com REST. O contrato de T03 passa a ser a referência. Todos os tópicos têm dois partições (`KAFKA_NUM_PARTITIONS: 2`, Anexo A.8).
**Consequências:** Tabela 28 do relatório (T40); `docs/contratos.md` e `internal/mensagens` (T03); `scripts/criar_topicos.sh` e `compose.yaml` (T06); encaminhamento dos comandos (T21, T22).
**RNF afetados:** RNF08 (interoperabilidade entre componentes).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D4 — Comunicação do Gestor com os serviços (C0)
**Estado:** ACEITE
**Contexto:** O M2 diz que «as consultas e configurações pedidas pelo Gestor usam REST através do C0» (secção 7.5), e a Tabela 28 não inclui comandos. O repositório faz o C0 publicar em `comandos-gestor` e ler `respostas-gestor`, e ler de projeções próprias (`leitura.*`, ver `sql/operacional/07_leitura.sql`). O Gestor fala só com o C0, por HTTPS.
**Opções:**
- A) Escritas por `comandos-gestor` e `respostas-gestor`; leituras pelas projeções do próprio C0; REST/OpenAPI só entre o browser e o C0. Prós: o C0 não depende da disponibilidade de cada serviço para responder; as alterações passam pelo mesmo caminho que os eventos. Contras: uma escrita tem latência assíncrona e é preciso correlação (`correlacao_id`).
- B) REST entre o C0 e cada serviço, como no M2. Prós: fluxo síncrono e mais simples de depurar. Contras: o C0 fica acoplado a cada serviço, e a falha de um serviço torna a interface inoperante.
**Recomendação:** Opção A. Mantém o padrão orientado a eventos e permite a falha isolada de um componente (RNF09/isolamento). O REST fica só na fronteira com o Gestor, como o M2 já prevê para a autenticação. Esta opção muda o diagrama de implementação, por isso deve ficar escrita.
**Consequências:** Secção 7.5 e diagrama de implementação (T40); `internal/gestor` e `internal/pedidoresposta` (T16, T22); C0 e aplicação web (T22–T25); T27 e T32 usam o mesmo mecanismo.
**RNF afetados:** RNF04 (o C0 continua a ser o ponto único de autenticação), RNF08.
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D5 — Acesso à base de dados operacional (C9)
**Estado:** ACEITE
**Contexto:** O M2 mostra o protocolo «SQL» entre os serviços e as bases de dados (secção 7.8). No repositório, só o C9 tem credenciais da instância `mysql-operacional` (`sql/operacional/02_utilizador_c9.sh`). Os outros componentes pedem leituras e escritas por `pedidos-bd`/`respostas-bd` através de `internal/acessobd`. Isto acrescenta um salto Kafka a cada acesso, o que pode afetar o RNF01 (desempenho). O C2 é o caso mais sensível, porque escreve em `estado_virtual` a cada evento validado.
**Opções:**
- A) Manter o C9 como único acesso, incluindo o C2, desde que a medição da T16 dê p95 < 50 ms por pedido. Se não der, o C2 ganha credenciais próprias só para o esquema `estado_virtual`. Prós: segurança concentrada num só componente (RNF04). Contras: o salto Kafka pode ser lento.
- B) Dar a cada serviço as suas credenciais e o acesso direto ao seu esquema (como no M2). Prós: menos latência e menos código. Contras: mais superfície de ataque e mais utilizadores MySQL para gerir.
**Recomendação:** Opção A, mas só com a medição feita. Fica `PROPOSTA` até a T16 mostrar os números. Se o p95 não cumprir o limite, a decisão passa a B apenas para o C2 (e só para `estado_virtual`), e o restante continua pelo C9.
**Medição (T16):** p95 de 44,7 ms por pedido, com 2000 pedidos e duas réplicas do C9. Cumpre o limite de 50 ms, por isso o C2 continua a usar o C9.
**Consequências:** `sql/operacional/02_utilizador_c9.sh` e `03_estado_virtual.sql` (T16, T17, T18); medição de desempenho (T16, T37); RNF01 (T37).
**RNF afetados:** RNF01 (desempenho), RNF04 (segurança de acesso).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D6 — Tópico `simulacao-resultados` e o C7
**Estado:** ACEITE
**Contexto:** O M2 diz que o C7 «não publica em nenhum tópico» (secção 7.5, RNF10). O repositório tem o tópico `simulacao-resultados` (chave `cenario_id`) publicado pelo C7 e lido pelo C0 (`scripts/criar_topicos.sh`). O C7 só se liga a `mysql-simulacao` (`sql/simulacao/02_utilizador_c7.sh`) e não deve escrever em tópicos de operação.
**Opções:**
- A) Aceitar: o C7 publica só resultados de simulação, nunca estado nem alocações. A ACL do Kafka garante-o (T38). Prós: o C0 consegue mostrar os resultados sem ler a base de simulação. Contras: o M2 tem de ser corrigido.
- B) Retirar o tópico e o C0 lê os resultados da base `mysql-simulacao` — quebra o isolamento do C0 (só o C7 se liga à base de simulação). Contras: a regra de isolamento (RNF10) passa a ter exceção.
**Recomendação:** Opção A. Preserva o isolamento porque o C7 só escreve no seu armazenamento e em `simulacao-resultados`, e nenhum outro componente publica nesse tópico.
**Consequências:** Secção 7.5 do relatório (T40); ACL (T38); `cmd/c7-simulacao` e `cmd/c0-gateway` (T35, T24).
**RNF afetados:** RNF10 (isolamento da simulação), RNF11 (reprodutibilidade).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D7 — Versão do Go
**Estado:** ACEITE
**Contexto:** O M2 indica Go 1.26 na Tabela 29 (radar tecnológico). O repositório usa Go 1.27.4 (`go.mod`) e `golang:1.27-alpine` (`Dockerfile`). Não há requisito funcional ligado à versão.
**Opções:**
- A) Atualizar o radar para Go 1.27 — o relatório fica coerente com o código. Prós: uma linha a alterar. Contras: nenhum.
- B) Baixar o `go.mod` para 1.26 — retrocede o repositório sem motivo técnico. Contras: perde-se o suporte da versão atual e obriga a alterar o Dockerfile.
**Recomendação:** Opção A. É uma correção documental sem impacto no código.
**Consequências:** Tabela 29 do relatório (T40); `go.mod` e `Dockerfile` já estão corretos.
**RNF afetados:** Nenhum diretamente (escolha tecnológica).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D8 — Numeração dos objetos 4SRS
**Estado:** ACEITE
**Contexto:** O M2 numera os objetos da topologia como O2.4.x (por exemplo O2.4.1.d «Configuração e Restrições dos Cais», O2.4.4.d «Inventário de Sensores e Cancelas»; secção 7.7). Os comentários SQL no repositório usam O2.3.x em `sql/operacional/04_topologia.sql` (O2.3.1.d a O2.3.4.d). Além disso, `sql/operacional/05_alocacao.sql` refere O2.1.3.d, que não existe no M2 (a alocação tem O2.1.2.d «Registo de Atribuições e Realocações»). Não há impacto de comportamento, só de rastreabilidade.
**Opções:**
- A) Usar a numeração do relatório (O2.4.x para a topologia) e corrigir os comentários SQL nos ficheiros novos — mantém a rastreabilidade com o M2. Os ficheiros `01`–`07` não se alteram (regra da secção 7 do contexto). Prós: uma numeração única. Contras: os comentários dos ficheiros antigos ficam errados.
- B) Manter a numeração do repositório e corrigir o relatório — obriga a reescrever as tabelas do M2. Contras: mais trabalho documental.
**Recomendação:** Opção A. Os comentários novos (tarefas T05 em diante) seguem a numeração do relatório. Os ficheiros `01`–`07` ficam como estão, e a divergência fica registada aqui.
**Consequências:** Comentários de `sql/operacional/04_topologia.sql` e `05_alocacao.sql` (T05); tabela de rastreabilidade do relatório (T40).
**RNF afetados:** RNF09 (rastreabilidade).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D9 — Testes de integração (T36): desvios da especificação
**Estado:** ACEITE
**Contexto:** A especificação da T36 foi escrita antes de os serviços saírem do perfil `servicos` e antes de existir o C7. Alguns pontos não se aplicam tal como estão escritos.
**Desvios:**
- O script não usa `--profile servicos`: os serviços de produção já não têm perfil, e o C7 (que ainda o tem) não existe, por isso a construção falharia. Levanta `docker compose up -d` mais o `emulador-gateway` (o C8 precisa dele). O simulador é construído pelo script e arrancado pelo `TestDemo`.
- Espera própria pelo `healthy` (180 s) em vez de `docker compose up --wait`: o `--wait` desiste ao primeiro reinício, e o C2 reinicia no arranque até o C3 publicar a topologia.
- Sem `.env`, o script cria-o a partir do `.env.example` com `GESTOR_PALAVRA_PASSE` aleatória, porque o C0 recusa `mudar-isto`. Um `.env` existente não é alterado.
- O «Compose de teste» é `teste/integracao/compose.teste.yaml`, junto ao `compose.yaml` por `COMPOSE_FILE`: `LIMIARES_SYNC=SENSOR_VAGA=45s/90s` (os heartbeats da demo são de 30 s) e as variáveis `RECONSTRUIR` e `CONFIRMAR_RECONSTRUCAO` do C2, para o `TestReconstrucao`.
- `TestFimReservaComPresenca`: sem simulador não há escalas, por isso o teste publica a escala do serviço diretamente no tópico `escalas`, como faria o adaptador do C1.
- `TestReinicioC2` usa `stop` e `start` em vez de `restart`, e envia eventos com o C2 parado. Assim prova a retoma e não apenas o reinício.
- `TestDemo` chama `t.Parallel()`. Um teste paralelo só começa depois de todos os sequenciais, e o simulador mexe em lugares e cais ao acaso, por isso tem de correr no fim.
- O `go test` tem `-timeout 25m` em vez de 15m. Medido: 512–518 s em 3 execuções, das quais cerca de 250 s são da demonstração em tempo real. A folga cobre uma máquina de CI mais lenta.
- No macOS, o script corre o `go test` com `caffeinate -i`. Se o Mac adormecer, a VM do Docker para e os prazos dos testes deixam de valer.
- Na CI, o `pull_request` passa a reagir também a `labeled`. Sem isso, pôr a etiqueta `integracao` num PR não corria o job.
**RNF afetados:** RNF02, RNF03, RNF06 (verificação).
**Decidido por / em:** Equipa, 2026-12-31

---

## D10 — Objetivo numérico do RNF01 (T37)
**Estado:** ACEITE
**Contexto:** A T37 propõe, com 50 eventos/s durante 5 min: p95 de `recebido_em → estado publicado pelo C2` < 1 s, p95 de `GET /api/estado` < 200 ms e zero eventos perdidos. O primeiro limite é impossível por construção. O C1 só publica um evento depois de o reter durante `JANELA_ORDENACAO` (2 s, T13), para o poder reordenar, e liberta a cada janela/4. Cada evento passa entre 2 s e 2,5 s no C1 antes de o gémeo o ver.
**Opções:**
- A) Separar o que é escolha de desenho do que é desempenho. Total `recebido_em → estado publicado` com p95 < `JANELA_ORDENACAO` + 1 s (3 s com a omissão). A parte do gémeo, `publicado em eventos-validados → estado publicado`, com p95 < 1 s. Mantêm-se o p95 de `GET /api/estado` < 200 ms e zero perdidos. Prós: mede o que o sistema controla e mantém a reordenação. Contras: o número total visível ao Gestor é de cerca de 2,5 s.
- B) Encurtar a `JANELA_ORDENACAO` (por exemplo 500 ms) e manter o < 1 s total. Prós: mapa mais imediato. Contras: eventos atrasados mais de 500 ms passam a ser FORA_DE_SEQUENCIA em vez de reordenados; é preciso rever a T13, a T15 e o cenário de demonstração.
**Recomendação:** Opção A. A janela de 2 s é uma decisão de qualidade dos dados (eventos fora de ordem dos sensores), e 2,5 s não compromete a operação de um terminal em que as manobras duram minutos.
**Consequências:** `cmd/medir-desempenho` reporta os dois limites; `docs/desempenho.md` (T37); Tabela 30 do relatório (T40).
**Desvios da especificação da T37:**
- A medição corre com `docker compose up -d --build`, sem o simulador, e não com `make up-teste`. O simulador escreve nos mesmos 40 lugares, e uma ocupação sobre um lugar já ocupado não publica estado.
- A medição de 5 min no portátil de desenvolvimento serve de referência, não de medição final: falta repeti-la no ambiente da apresentação.
- Métricas: no C2, `conflitos_bd` passa a chamar-se `conflitos`, como na T37. No C1, `duplicados` soma-se a `rejeitados_duplicado`, que fica. No C4, C5 e C6, a duração do ciclo mantém os nomes que já tinha (`duracao_ciclo_alocacao`, `duracao_ciclo_previsao`, `indicadores_ciclo`), porque o C6 tem mais de um ciclo. O `clientes_sse` do C0 é um valor lido na hora (`metricas.Registo.Valor`), não um contador.
**RNF afetados:** RNF01 (desempenho).
**Decidido por / em:** Equipa, 2027-01-01, opção A.

---

## D11 — Preparação da demonstração (T39): desvios da especificação
**Estado:** ACEITE
**Contexto:** A especificação da T39 foi escrita antes de os serviços saírem do perfil `servicos` e parte do princípio de que o C7 existe.
**Desvios:**
- `scripts/demo.sh` não usa `--profile servicos` nem `make reset`: a construção do C7, que não tem código, falharia, e o `make reset` não apaga os contentores do perfil `teste`. Usa `docker compose --profile teste down -v`, levanta os serviços sem perfil e o `emulador-gateway`.
- Constrói as imagens antes de apagar os dados e pede confirmação se já houver contentores do projeto (`--sim` salta a pergunta).
- `scripts/compose.demo.yaml` liga `SINALIZACAO_ATIVA` no C4. Assim os painéis funcionam na demonstração, qualquer que seja o valor no `compose.yaml`. Pressupõe a opção A da D2.
- Sem `.env`, cria-o com uma `GESTOR_PALAVRA_PASSE` aleatória, como o script da T36.
**RNF afetados:** RNF07; RNF12 (sinalização, ver D2).
**Decidido por / em:** Equipa, 2026-12-31

---

## D12 — Pseudonimização na origem, exportação e conservação (T34)
**Estado:** ACEITE
**Contexto:** `eventos-validados` tem retenção infinita, porque é a origem do estado (event sourcing). Apagar dados pessoais depois de publicados não é possível sem quebrar esse princípio.
**Decisão proposta:** o C1 troca o `viatura_id` por um pseudónimo (HMAC-SHA256 com segredo, `P-` e 16 hexadecimais) antes de publicar eventos e escalas. O C1 não arranca com um segredo de menos de 32 caracteres e avisa no log se for o de exemplo.
**Desvios da especificação da T34:**
- As anomalias publicavam o evento original com o `viatura_id` em claro, o que a especificação não previa. O valor passa a `"[removido]"`, mesmo em JSON truncado. Não leva pseudónimo, para não haver mais um sítio a limpar no fim do prazo.
- Páginas de 2000 linhas em vez de 5000: com 5000, a resposta do C9 passava do limite de 1 MB de uma mensagem Kafka.
- Máximo de `MAX_LINHAS_EXPORTACAO` (500 000) linhas por exportação, além dos 31 dias. O C0 espera até 60 s por `exportacao.criar`. Os comandos do C6 correm um de cada vez, por isso uma exportação grande atrasa os outros.
- `exportacao.anonimizar_antigos` recebe o instante de corte (`antes_de`) e um limite de linhas, em vez de `dias`: o prazo é calculado com o relógio do C6 e as transações ficam curtas.
- A conservação corre também no arranque do C6. Só com o ticker de 24 h, um serviço reiniciado todos os dias nunca apagava nada.
- O CSV protege os textos que começam por `=`, `+`, `-` ou `@`, que uma folha de cálculo leria como fórmulas.
- O segredo passa do C6 para o C1, o único que precisa dele.
- `sql/operacional/16_exportacao.sql` acrescenta dois índices. Só corre em volumes novos; sem ele a exportação funciona, mas é mais lenta.
- Interface na aba Indicadores («Exportar dados»), porque a O3.3.1.i pede uma.
**Limites conhecidos:**
- É pseudonimização, não anonimização: quem tiver o segredo e uma lista de matrículas consegue refazer a ligação.
- Os pseudónimos ficam em `eventos-validados` sem prazo. Uma reconstrução do C2 volta a gravá-los na base de dados, até à passagem seguinte da conservação.
- Dados anteriores à T34 continuam em claro nos volumes existentes. É preciso `make reset`. A exportação deixa em branco qualquer valor sem a forma de um pseudónimo.
**RNF afetados:** RNF05, RNF04 (auditoria), RNF08.
**Decidido por / em:** Equipa, 2026-12-31

---

## D13 — Regras do motor de simulação e versões dos cenários (T35)
**Estado:** ACEITE
**Contexto:** A especificação da T35 deixa em aberto alguns pontos que mudam os números da simulação ou a forma de a usar.
**Regras do motor:**
- Quem ocupa um cais no momento da fotografia sai à hora prevista na escala, se houver um serviço em curso com esse cais como preferido. Sem escala que o explique, sai ao fim de 10 minutos. O C7 não lê o tópico `alocacoes`, por isso não sabe quem foi realocado.
- Um serviço cuja hora de chegada já passou no momento da fotografia não volta a chegar, mesmo que esteja só atrasado.
- `conflitos` conta as chegadas que encontram o cais preferido ocupado por quem já devia ter saído, com a regra do C4 (`alocacao.DetetarConflitos`). O motor atribui cais à chegada, não antes, por isso o número não é comparável com os conflitos reais do C4.
- Há uma só fila. Quando chega uma viatura, quem já esperava tenta primeiro.
- Com multiplicador abaixo de 1, cada chegada da escala fica com essa probabilidade.
- Os sorteios fazem-se antes de a simulação começar. Dois cenários que só diferem nos cais fechados têm as mesmas chegadas e os mesmos atrasos.
**Outros desvios:**
- Um cenário não se altera. Mudar os parâmetros cria uma linha nova em `simulacao.cenario`, com o identificador da primeira e o sufixo `-v2`, `-v3`… Assim a versão anterior mantém os seus resultados e o esquema não muda.
- `resultado.resultados` guarda só as métricas. A comparação calcula-se na altura de mostrar, porque depende de o cenário neutro já ter sido executado, e gravá-la quebrava a igualdade byte a byte (RNF11).
- A referência neutra tem de ter a mesma fotografia e a mesma duração.
- A fotografia não guarda identificadores de viatura, nem o pseudónimo: o prazo de conservação da D12 não chega à base de simulação.
- `simulacao.listar` devolve também as referências e o último resultado de cada cenário. Sem isso, a página perdia os resultados ao recarregar.
- `POST /api/simulacoes/{id}/executar` responde 202, porque a simulação corre em segundo plano. Uma paragem do C7 a meio deixa o cenário `FALHADO`, e pode voltar a executar-se.
**Limites conhecidos:**
- A igualdade byte a byte vale para a mesma versão do motor. Se as regras mudarem, os resultados antigos não se repetem.
- Uma viatura realocada pode sair do cais cedo demais na simulação, e os serviços atrasados não entram. Os dois efeitos pesam sobretudo no início da simulação. Os resultados servem para comparar cenários da mesma fotografia, não como previsão exata.
**RNF afetados:** RNF10, RNF11, RNF05.
**Decidido por / em:** Equipa, 2027-01-01, opção A: aceitar as regras tal como estão, com os limites acima.

---

## D14 — Autenticação e ACL do Kafka (T38)
**Estado:** ACEITE
**Contexto:** A especificação da T38 não funciona à letra num broker com um só nó, e a tabela de tópicos do contexto não coincidia com o que o código faz.
**Desvios:**
- `KAFKA_SUPER_USERS` é `User:admin;User:ANONYMOUS`, e não só `User:admin`. Os listeners `CONTROLLER` e `INTERBROKER` são PLAINTEXT, como a especificação pede, e nesses o utilizador é sempre `ANONYMOUS`. Sem a permissão, o broker recusava-se a si próprio. Para não abrir uma porta, os dois só escutam em `127.0.0.1` dentro do contentor. Pela `INTERNA` e pela `EXTERNA` ninguém entra como `ANONYMOUS`.
- O `kafka-init` partilha a rede do contentor do Kafka e usa o `INTERBROKER`. É a forma de criar o primeiro utilizador sem uma palavra-passe prévia.
- As ACL seguem o que cada serviço usa de facto: o C6 lê `escalas` (o contexto não o dizia), e o C1 e o C8 não usam o C9 (o contexto admitia-o). As tabelas do contexto e de `docs/contratos.md` foram corrigidas.
- O `criar_acls.sh` também retira as ACL que não estão na tabela. Uma permissão criada à mão desaparece no arranque seguinte.
- `scripts/segredos_kafka.sh` acrescenta ao `.env` as 11 palavras-passe em falta. `make up`, a demonstração e os testes chamam-no.
- As ferramentas de linha de comandos e os testes entram como `admin`.
**Limites conhecidos:** não há TLS, e o C9 não distingue que operações cada serviço pode pedir (`docs/seguranca_kafka.md`).
**RNF afetados:** RNF04, RNF10, RNF12.
**Decidido por / em:** Equipa, 2027-01-01: aceitar a configuração tal como está implementada, com os limites acima.

---

## Pressupostos assumidos até à decisão

As decisões D1 a D8 foram aceites a 2027-01-01 e confirmam estes pressupostos, que são a arquitetura do repositório (secção 3 de `docs/tarefas/00-CONTEXTO-AGENTE.md`):

- Dez componentes, C0 a C9, mais o emulador do gateway (D1).
- A sinalização é feita só por `SINALIZACAO` através do C8, com o emulador. A ação física é simulada (D2).
- Dezasseis tópicos com dois partições, com o contrato em `docs/contratos.md` (D3).
- O Gestor fala só com o C0, que escreve por `comandos-gestor` e lê de projeções próprias (D4).
- Só o C9 acede à base operacional (D5).
- O C7 publica só em `simulacao-resultados` (D6).
- Go 1.27 (D7) e a numeração de objetos do relatório para os itens novos (D8).

Qualquer alteração a estes pressupostos depende da decisão da equipa e passa a ser registada aqui como `ACEITE`, `REJEITADA` ou `SUBSTITUÍDA`.

---

## Perguntas para a reunião

Sem perguntas em aberto: as decisões D1 a D14 estão todas aceites.
