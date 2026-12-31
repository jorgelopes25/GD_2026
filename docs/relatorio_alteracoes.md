# Alterações ao relatório M2

Texto e tabelas prontos a colar no próximo relatório, para o que lá está escrito corresponder ao que foi implementado.

- **Base:** `M2_GD_CRAFT.docx.pdf`, versão de 17 de dezembro de 2026. As páginas indicadas são as impressas no rodapé.
- **Antes de colar:** várias alterações dependem de decisões que ainda estão `PROPOSTA` em `docs/decisoes.md`. Cada secção indica a sua. O texto segue sempre a opção recomendada, que é a que está implementada. Se a equipa decidir outra coisa, a secção tem de ser revista.

| # | Alteração | Onde, no M2 | Depende de |
|---|---|---|---|
| 1 | RNF12 reformulado | Tabela 11, 4.6, 6.3, 7.4.8, 7.8 | D2 |
| 2 | Componentes | 7.6, Tabela 27 | D1, D4, D5, D6 |
| 3 | Tópicos | 7.6, Tabela 28 | D3 |
| 4 | Radar tecnológico | Tabela 29 | D5, D7 |
| 5 | Rastreabilidade com testes | Tabela 30 | D1, D2, D10, D14 |
| 6 | Estrutura das mensagens | 4.3 | D3 |
| 7 | Deteção de fonte indisponível | 4.5 | — |
| 8 | Diagramas | Figuras das páginas 39 e 44, 7.8 | D1 a D6 |
| 9 | Legendas e numeração | todo o documento | — |
| 10 | Resultados | 7.9 e capítulo 8 | D10 |

---

## 1. RNF12 — Ausência de atuação física

**Justificação:** decisão D2; tarefas T28, T29 e T38. O sistema passou a enviar estados a painéis de sinalização, o que a redação atual proíbe.

### 1.1. Tabela 11 (página 24), linha RNF12

**Atual:** «O sistema não envia comandos a cancelas, barreiras ou outros equipamentos.»

**Novo:**

| ID | Requisito | Descrição resumida |
|---|---|---|
| RNF12 | Ausência de atuação física | O sistema não envia comandos a cancelas, barreiras ou sensores. Só pode enviar estados a atuadores de sinalização registados na topologia. |

### 1.2. Secção 4.6 (página 13), os dois últimos parágrafos

**Atual:** a atuação não contempla «o envio de comandos físicos para cancelas, barreiras ou outros equipamentos».

**Novo:**

> A atuação mantém-se limitada à informação. O sistema não envia comandos a cancelas, barreiras ou sensores, nem autoriza ou impede o movimento de viaturas. A única saída para equipamento são os painéis de sinalização dos cais, que mostram um de quatro estados: livre, atribuído, ocupado ou alerta. No protótipo, estes painéis são emulados.
>
> Esta delimitação respeita o RNF12 — Ausência de Atuação Física, e é garantida em três pontos independentes: a base de dados só aceita atuadores do tipo sinalização; o componente de atuação (C8) recusa qualquer comando dirigido a outro tipo de equipamento; e o intermediário de eventos só permite que o C4 publique comandos de atuação e que o C8 os leia.

### 1.3. Secção 6.3 (página 19), parágrafo a seguir à Tabela 9

**Atual:** «A categoria de atuadores corresponde exclusivamente à atuação digital, não implicando a existência de mecanismos de controlo físico da infraestrutura.»

**Novo:**

> A categoria de atuadores corresponde à comunicação com o condutor e aos painéis de sinalização dos cais. Ambos apresentam informação. Não existem mecanismos de controlo físico da infraestrutura.

Na Tabela 9, linha «Atuadores»: `Interface de Comunicação com o Condutor; painéis de sinalização (C8).`

### 1.4. Secção 7.4.8 (página 33)

**Atual, primeira frase:** «O sistema não envia comandos a cancelas, barreiras ou outros equipamentos.»

**Novo, primeira frase:**

> O sistema não envia comandos a cancelas, barreiras ou sensores. Só pode enviar estados a atuadores de sinalização registados na topologia.

**Novo, a acrescentar depois do último parágrafo:**

> A sinalização acrescentada na implementação não altera esta avaliação. O fluxo dos equipamentos para o gémeo continua sem retorno: o componente de aquisição só recebe. Os estados dos painéis seguem por um caminho separado, com tópicos e componente próprios (C4 → C8).

As notas da Tabela 23 resultam do julgamento da equipa. Os critérios «Os dados dos equipamentos só entram, nunca saem» e «A arquitetura não prevê nenhum caminho do virtual para os equipamentos» foram pontuados sem painéis de sinalização: a equipa deve confirmar que mantém as notas.

---

## 2. Componentes

**Justificação:** decisões D1, D4, D5 e D6.

### 2.1. Secção 7.6, texto (páginas 35 e 36)

**Atual:** os 42 objetos são agrupados «em oito componentes»; as consultas e configurações usam REST através do C0; o C7 lê cópias dos C2 a C5 por REST e «não publica em nenhum tópico»; são acrescentados quatro elementos.

**Novo:** na frase introdutória, trocar «em oito componentes, segundo quatro regras» por «em oito componentes (C0 a C7), segundo quatro regras». Substituir as três últimas regras por:

> - As interfaces do Gestor concentram-se num componente de entrada (C0), que é também o ponto único de autenticação (RNF04).
> - Os componentes comunicam por eventos através de tópicos de um intermediário (Tabela 28). O Gestor fala por REST só com o C0. O C0 lê de projeções próprias, atualizadas pelos eventos, e traduz cada alteração pedida num comando publicado no tópico `comandos-gestor`. A resposta volta por `respostas-gestor`.
> - A simulação (C7) lê uma cópia dos tópicos `configuracao`, `estado` e `escalas`, e escreve no seu próprio armazenamento. Só publica em `simulacao-resultados` e `respostas-gestor`, nunca em tópicos de operação (RNF10).

Substituir o parágrafo «A consolidação acrescenta quatro elementos…» por:

> A implementação acrescentou dois componentes que não têm objetos na arquitetura lógica. O C8 Atuação concentra a única saída para equipamento, os painéis de sinalização, e recusa qualquer outro destino (RNF12). O C9 Acesso a Dados é o único com credenciais da base operacional: os outros componentes pedem-lhe leituras e escritas por eventos, a partir de uma lista fechada de operações (RNF04, RNF06).
>
> Foram ainda acrescentados elementos que os padrões e os requisitos exigem: a autenticação e as sessões no C0; o adaptador de escalas horárias e o pseudonimizador de viaturas no C1; o vigilante de sincronização no C2; a avaliação de regras de alerta e a conservação de dados no C6; e um temporizador interno no C4, no C5 e no C6, que concretiza o ator Temporizador.

### 2.2. Tabela 27 (páginas 36 a 38)

**Atual:** oito linhas, C0 a C7. Os objetos 4SRS mantêm-se todos, com a numeração do M2 (D8).

**Novo:**

| Componente | Pacote | Objetos 4SRS | Acrescentado | Padrão interno |
|---|---|---|---|---|
| C0 Gateway e Aplicação do Gestor | Transversal | O2.4.1.i Editor de Topologia do Parque; O1.3.i Interface de Apresentação da Previsão; O3.1.3.i Painel de Indicadores de Utilização; O3.2.1.i Interface de Gestão de Alertas; O3.3.1.i Interface de Exportação de Dados; O4.1.1.i Interface de Gestão de Cenários; O4.2.2.i Painel de Resultados de Simulação | Autenticação e sessões; auditoria dos comandos; projeções de leitura; ecrã do condutor | Ponto único de entrada (RNF04) |
| C1 Aquisição | P1 | O1.1.1.i Interface de Sensores de Vaga; O1.2.1.i Interface de Dispositivos GPS e Cancelas; O1.1.1.c Controlador de Ocupação das Vagas; O1.2.1.c Controlador de Acessos ao Parque | Adaptador de escalas horárias; adaptador ZIG SIM; pseudonimizador | Pipes and filters: receção → validação → deduplicação e ordenação → publicação |
| C2 Estado Virtual | P2 | O1.1.1.d Registo de Estado e Eventos das Vagas; O1.2.1.d Registo de Movimentos e Ocupação do Parque | Vigilante de sincronização | CQRS: modelo de leitura projetado dos eventos validados |
| C3 Topologia | P3 | O2.4.1.c Validador de Topologia do Parque; O2.4.4.c Controlador de Sensores e Cancelas; O2.4.1.d Configuração e Restrições dos Cais; O2.4.2.d Configuração dos Lugares de Estacionamento; O2.4.3.d Rede de Circulação Interna; O2.4.4.d Inventário de Sensores e Cancelas | Registo de atuadores de sinalização | Configuração publicada como eventos |
| C4 Alocação | P4 | O2.1.2.c Motor de Atribuição de Lugares; O2.2.1.c Controlador de Realocação de Viaturas; O2.2.2.c Controlador de Libertação de Lugares e Cais; O2.1.2.d Registo de Atribuições e Realocações; O2.1.2.i Interface de Comunicação com o Condutor | Temporizador interno; comandos de sinalização | Consumidor de estado e escalas |
| C5 Previsão | P5 | O1.3.c Motor de Previsão de Lotação; O1.3.d Registo de Previsões de Lotação | Temporizador interno | Consumidor de estado e escalas |
| C6 Gestão de Indicadores | P6 | O3.1.2.c Motor de Cálculo e Comparação de Indicadores; O3.1.2.d Repositório de Indicadores de Utilização; O3.2.1.c Gestor de Regras de Alerta; O3.2.1.d Regras de Alerta e Versões; O3.2.3.d Registo de Alertas Emitidos; O3.3.2.c Extrator e Anonimizador de Dados; O3.3.3.c Gestor de Exportações; O3.3.3.d Ficheiros de Exportação; O3.3.4.d Registo de Auditoria de Exportações | Avaliação de regras de alerta; registo de anomalias; conservação de dados; temporizador interno | Três módulos num só serviço |
| C7 Simulação | P7 | O4.1.1.c Gestor de Cenários de Simulação; O4.1.1.d Cenários de Simulação e Versões; O4.1.2.c Construtor do Cenário de Referência; O4.1.2.d Cenários de Referência; O4.2.1.c Motor de Simulação; O4.2.1.d Resultados e Comparações de Simulação; O4.2.2.c Comparador de Resultados de Simulação | — | Isolado: lê uma cópia dos eventos e escreve no seu armazenamento |
| C8 Atuação | — | Sem objeto 4SRS | Envio de estados aos painéis de sinalização, com guarda do RNF12 | Consumidor de comandos com confirmação |
| C9 Acesso a Dados | — | Sem objeto 4SRS (persiste os objetos `.d` de C2 a C6) | Lista fechada de operações; registo de pedidos já processados | Pedido e resposta sobre eventos |

Nota para a tabela, em texto:

> O ecrã do condutor (O2.1.2.i) é decidido pelo C4 e apresentado pelo C0, para o terminal do condutor não aceder diretamente a um serviço interno. O simulador de eventos e o emulador dos painéis são equipamento de ensaio e não contam como componentes.

---

## 3. Tópicos de eventos (Tabela 28, páginas 39 e 40)

**Atual:** oito tópicos, sem chave de partição.

**Justificação:** decisão D3; `docs/contratos.md`. As permissões da T38 seguem esta tabela.

**Novo:**

> Todos os tópicos têm duas partições. A chave garante a ordem das mensagens do mesmo elemento. Os tópicos compactados guardam o último valor de cada chave.

| Tópico | Publica | Subscreve | Chave | Conteúdo |
|---|---|---|---|---|
| `eventos-validados` (retenção sem prazo) | C1 | C2, C6 | espaço | Entradas, saídas, ocupações e libertações já validadas |
| `anomalias` | C1, C2 | C6 | fonte, ou espaço | Eventos rejeitados, fontes indisponíveis e o motivo |
| `escalas` | C1 | C4, C5, C6, C7 | serviço | Chegadas e partidas previstas |
| `configuracao` (compactado) | C3 | C0, C1, C2, C4, C5, C6, C7, C8 | tipo e identificador | Cais, lugares, vias, sensores, cancelas e atuadores |
| `estado` | C2 | C0, C4, C5, C6, C7 | espaço ou parque | Alterações ao estado do terminal |
| `previsoes` | C5 | C0, C6 | tipo de espaço | Lotação prevista |
| `alocacoes` | C4 | C0, C6 | espaço | Atribuições, conflitos, realocações e libertações |
| `alertas` | C6 | C0 | alerta | Alertas a apresentar ao Gestor |
| `indicadores` | C6 | C0 | nome e âmbito | Indicadores de utilização calculados |
| `comandos-gestor` | C0 | C3, C4, C6, C7 | correlação | Alterações pedidas pelo Gestor |
| `respostas-gestor` | C3, C4, C6, C7 | C0 | instância que pediu | Resultado de cada comando |
| `pedidos-bd` | C0, C2, C3, C4, C5, C6 | C9 | ordenação do pedido | Leituras e escritas na base operacional |
| `respostas-bd` | C9 | quem pediu | instância que pediu | Resultado de cada pedido |
| `comandos-atuacao` (compactado) | C4 | C8 | atuador | Estado a mostrar em cada painel |
| `confirmacoes-atuacao` | C8 | C4 | atuador | Confirmação ou falha do envio |
| `simulacao-resultados` | C7 | C0 | cenário | Resultados das simulações |

Diferenças que convém conhecer se alguém comparar com o M2: o C4 deixou de subscrever `previsoes`, e as anomalias também vêm do C2.

---

## 4. Radar tecnológico (Tabela 29, páginas 40 a 42)

**Justificação:** decisões D5 e D7; tarefas T10, T16, T23 e T38.

| Linha | Atual | Novo |
|---|---|---|
| Linguagem dos serviços, Escolha | Go 1.26 | Go 1.27 |
| Intermediário de eventos, Escolha | Apache Kafka 4.x (modo KRaft) | Apache Kafka 4.3 (modo KRaft), com autenticação SASL/SCRAM e permissões por componente |
| Persistência, Justificação (acrescentar no fim) | — | Só o componente C9 tem credenciais da instância operacional, e só o C7 as da instância de simulação. |
| Comunicação síncrona, Necessidade e Escolha | REST/HTTPS com JSON, documentado em OpenAPI | O mesmo, com a nota: usado entre o navegador e o C0. Entre componentes, a comunicação é feita por eventos. |
| Receção dos dispositivos, Justificação (acrescentar no fim) | — | O C1 recebe o ZIG SIM por UDP numa porta própria e converte as posições em entradas e saídas, por comparação com o perímetro do terminal. |

**Linhas novas:**

| Finalidade | Necessidade | Alternativas avaliadas | Escolha | Justificação |
|---|---|---|---|---|
| Palavras-passe do Gestor | RNF04 | — | bcrypt (`golang.org/x/crypto/bcrypt`) | Algoritmo lento por desenho e com sal incluído, mantido pela equipa do Go. É a única dependência acrescentada para a autenticação do Gestor. |
| Acesso à base operacional | RNF04, RNF06 | credenciais por serviço; componente único | Componente C9, com duas instâncias | Concentra as credenciais num só componente e só executa operações de uma lista fechada. Medido na T16: p95 de 44,7 ms por pedido, abaixo do limite de 50 ms. |

Não há registo de alternativas ao bcrypt avaliadas pela equipa. Por isso, a célula fica com «—».

**Parágrafo a seguir à tabela (página 42).** Mantêm-se as seis tecnologias. Trocar «e um gateway externo» por:

> e um gateway externo. A autenticação do Gestor usa uma biblioteca do ecossistema Go e a do intermediário de eventos é a do próprio Kafka, pelo que nenhuma das duas acrescenta uma tecnologia.

---

## 5. Rastreabilidade (Tabela 30, páginas 45 e 46)

**Atual:** quatro colunas, sem indicar como cada requisito foi verificado.

**Justificação:** decisões D1, D2, D10 e D14; tarefas T19, T35, T36, T37 e T38.

**Novo:**

| Requisito | Padrão ou tática | Elemento implementado | Prova |
|---|---|---|---|
| RNF01 — Desempenho | Orientada a eventos; CQRS | Tópicos Kafka; projeções de leitura no C0; C2 | Medição da T37 (`docs/desempenho.md`): o gémeo acrescenta 96 ms (p95) a cada evento; consulta do estado em 2,5 ms (p95) |
| RNF02 — Fiabilidade dos dados | Pipes and filters; event sourcing | C1 (validação, deduplicação, ordenação); vigilante do C2 | `TestEventoDuplicado`, `TestEventoInvalido`, `TestSensorDesconhecido`, `TestForaDeSequencia`, `TestFonteIndisponivel` |
| RNF03 — Disponibilidade | Orientada a eventos | Contentores independentes; C2 retoma do último evento lido | `TestReinicioC2`, `TestReconstrucao`, `TestRetomaAposParagemIgualAExecucaoContinua`, `TestFonteIndisponivel` |
| RNF04 — Segurança | Ponto único de entrada; menor privilégio | Autenticação, sessões e auditoria no C0; utilizador e permissões por componente no Kafka; C9 único com credenciais da base operacional | `TestAutenticacaoSemCookieDa401`, `TestAutenticacaoSextaTentativaDa429`, `TestSessaoExpiraAposQuinzeMinutosSemPedidos`, `TestAclSemCredenciaisValidasERecusado` |
| RNF05 — Privacidade e proteção de dados | Pseudonimização na origem; conservação limitada | Pseudonimizador do C1; exportação e conservação no C6 | `TestPrivacidadeEExportacao`, `TestNadaSaiDoC1ComViaturaEmClaro`, `TestConservacao` |
| RNF06 — Integridade dos dados | CQRS com event sourcing | C2 único a decidir o estado; transações do C9 em MySQL | `TestCapacidadeParque`, `TestRegistarTransicaoParqueNoLimiteFazRollbackDoEvento`, `TestReconstrucaoIgualAoEstadoIncremental` |
| RNF07 — Usabilidade | Estado indicado por cor, ícone e texto | Aplicação do Gestor no C0 | Verificação manual no navegador, com capturas em `docs/capturas/`. Não há teste automático nem ensaio com utilizadores |
| RNF08 — Interoperabilidade | Contratos explícitos | `api/openapi.yaml`; `docs/contratos.md`; exportação em CSV e JSON; adaptador de escalas do C1 | `TestExemplosValidosDeCadaTipo`, `TestExportarCSV`, `TestExportarJSON`, `TestLerRespostaEscalasSegueOContrato` |
| RNF09 — Manutenibilidade | Componentes por pacote 4SRS; configuração como eventos | Um contentor por componente; tópico `configuracao` | `TestInventarioAlteradoEmTempoRealMudaOResultado`, `TestRegraNovaVersaoUsadaNoCicloSeguinte`: a configuração muda sem reiniciar serviços |
| RNF10 — Isolamento das simulações | Serviço isolado; permissões no intermediário | C7 com MySQL próprio, sem permissão de escrita em tópicos de operação | `TestSimulacaoIsoladaEReproduzivel`, `TestSemAcessoOperacional`, `TestAclPublicacoesProibidas` |
| RNF11 — Reprodutibilidade das simulações | Semente única; cenários imutáveis | C7 guarda semente, parâmetros e versão | `TestSimulacaoIsoladaEReproduzivel`, `TestMesmaSementeMesmoResultado` |
| RNF12 — Ausência de atuação física | Fluxo de aquisição sem retorno; saída única e controlada | C1 só recebe; C8 só envia a painéis de sinalização | `TestSemCanaisDeSaida` (C1), `TestGuardaRNF12` (C8), `TestAclEmVigor` (só o C4 publica comandos, só o C8 os lê) |

---

## 6. Estrutura das mensagens (secção 4.3, páginas 9 a 11)

**Atual:** a Tabela 5 descreve o evento tal como sai do sensor. Falta o que o sistema lhe acrescenta.

**Justificação:** decisão D3; tarefas T03, T11 e T34.

**Novo, a acrescentar no fim da secção 4.3:**

> O evento da Tabela 5 é o que a fonte envia. Depois de o validar, o C1 acrescenta-lhe dois instantes: `recebido_em`, quando chegou ao sistema, e `validado_em`, quando passou a validação. A diferença entre `timestamp`, dado pela fonte, e `recebido_em` permite detetar relógios desacertados e medir atrasos. O identificador da viatura é substituído por um pseudónimo antes de ser publicado.
>
> Todas as mensagens trocadas entre componentes seguem dentro de um envelope comum, que identifica a mensagem sem ser preciso conhecer o conteúdo:

| Campo | Descrição |
|---|---|
| `mensagem_id` | Identificador único, ordenável no tempo |
| `tipo` | Tipo do conteúdo, por exemplo `evento_validado` |
| `versao_esquema` | Versão do contrato |
| `origem` | Componente que publicou |
| `instancia` | Instância do componente |
| `correlacao_id` | Liga um pedido ou comando à sua resposta |
| `criado_em` | Instante da publicação, em UTC |
| `payload` | Conteúdo, conforme o tipo |

> ```json
> {
>   "mensagem_id": "01JF000000000000000000000B",
>   "tipo": "evento_validado",
>   "versao_esquema": 1,
>   "origem": "c1-aquisicao",
>   "instancia": "c1-aquisicao-7f9c",
>   "correlacao_id": "",
>   "criado_em": "2026-12-17T10:30:00.170Z",
>   "payload": {
>     "evento_id": "EV-000123",
>     "fonte_id": "SENSOR-CAIS01",
>     "espaco_id": "CAIS01",
>     "viatura_id": "P-9f86d081884c7d65",
>     "tipo_evento": "OCUPACAO",
>     "estado": "OCUPADO",
>     "timestamp": "2026-12-17T10:30:00.123Z",
>     "recebido_em": "2026-12-17T10:30:00.150Z",
>     "validado_em": "2026-12-17T10:30:00.160Z"
>   }
> }
> ```

Esta tabela não tem número no M2. Ver a secção 9.

Na Tabela 5, o campo `estado` passa a: «Estado comunicado (OCUPADO ou LIVRE). Só existe em ocupações e libertações.»

---

## 7. Deteção de fonte indisponível (secção 4.5, página 12)

**Atual:** a tabela diz o que fazer quando uma fonte está indisponível, mas não como se sabe que está.

**Justificação:** tarefas T08 e T20.

**Novo, a acrescentar depois da tabela:**

> Um sensor de vaga que não comunica pode estar avariado, ou pode não ter tido nenhuma alteração para comunicar. Para distinguir os dois casos, cada sensor repete periodicamente o seu estado atual, mesmo sem mudança (*heartbeat*). No protótipo, fá-lo a cada 30 segundos.
>
> O componente de estado virtual vigia o último sinal de cada sensor. Ao fim de 90 segundos sem sinal, o espaço é assinalado como desatualizado. Ao fim de 300 segundos, como indisponível, e é registada uma anomalia, que dá origem a um alerta. O último estado válido mantém-se nos dois casos. Um novo sinal repõe a sincronização. Os dois prazos são configuráveis.
>
> As cancelas não estão abrangidas, porque só comunicam quando passa uma viatura.

---

## 8. Diagramas

**Justificação:** decisões D1 a D6 e D14. Lista para quem refizer os diagramas no draw.io.

### 8.1. Diagrama de componentes (página 39)

**Caixas a acrescentar**

| Caixa | Texto |
|---|---|
| C8 Atuação | `<<component>>`, sem pacote, «+ Guarda do RNF12» |
| C9 Acesso a Dados | `<<component>>`, sem pacote, «+ Lista fechada de operações» |
| Emulador de sinalização | fora do sistema, como equipamento de ensaio |

**Texto a acrescentar em caixas existentes**

| Caixa | Acrescentar |
|---|---|
| C0 | + Auditoria; + Projeções de leitura; + Ecrã do condutor |
| C1 | + Adaptador ZIG SIM; + Pseudonimizador |
| C2 | + Vigilante de sincronização |
| C3 | + Registo de atuadores |
| C4 | + Comandos de sinalização |
| C6 | + Registo de anomalias; + Conservação de dados |

**Ligações**

| Ação | Ligação | Observação |
|---|---|---|
| Retirar | as seis linhas azuis REST do C0 para C2, C3, C4, C5, C6 e C7 | substituídas por eventos |
| Alterar | C0 ↔ Intermediário | passa a ter dois sentidos: publica `comandos-gestor` e `pedidos-bd` |
| Alterar | C1 ↔ Intermediário e C3 ↔ Intermediário | passam a ter dois sentidos: o C1 lê `configuracao`; o C3 lê `comandos-gestor` e `respostas-bd` |
| Acrescentar | C7 ↔ Intermediário | lê `configuracao`, `estado`, `escalas` e `comandos-gestor`; publica `simulacao-resultados` e `respostas-gestor` |
| Acrescentar | C8 ↔ Intermediário | lê `configuracao` e `comandos-atuacao`; publica `confirmacoes-atuacao` |
| Acrescentar | C9 ↔ Intermediário | lê `pedidos-bd`; publica `respostas-bd` |
| Acrescentar | C8 → Emulador de sinalização | HTTP, só estados de painéis |

**Legenda:** retirar «REST/HTTPS a partir do gateway» e «C7 lê cópias de C2 a C5 por REST, só em leitura». Acrescentar «HTTP para os painéis de sinalização».

### 8.2. Diagrama de implementação (página 44)

**Nós a acrescentar**

| Nó | Conteúdo | Onde |
|---|---|---|
| Contentor atuação | `atuacao (Go) — C8` | rede interna |
| Contentor acesso a dados | `acesso-dados (Go) — C9`, com a indicação «2 instâncias» | rede interna |
| Emulador do gateway de sinalização | `emulador-gateway (Go)` | fora da rede dos componentes, assinalado como ensaio |
| Simulador | `simulador (Go)`, gera eventos e serve a escala horária | fora da rede dos componentes, assinalado como ensaio |

**Texto a alterar**

| Nó | Alteração |
|---|---|
| Contentor Kafka | `Apache Kafka 4.3 (KRaft)`, com «SASL/SCRAM e permissões por componente» e «16 tópicos» |
| Contentor MySQL operacional | esquemas `estado_virtual`, `topologia`, `alocacao`, `previsao`, `indicadores`, `leitura` e `controlo` |

O esquema `controlo` guarda os pedidos já processados pelo C9, para um pedido repetido não ser executado duas vezes.

**Ligações**

| Ação | Ligação |
|---|---|
| Retirar | as linhas `<<REST>>` do gateway para C2, C3, C4, C5, C6 e C7 |
| Retirar | as linhas `<<REST>> só leitura` do C7 |
| Retirar | as linhas `<<SQL>>` de C2, C3, C4, C5 e C6 para o MySQL operacional |
| Retirar | a linha `<<HTTPS*>>` entre o contentor de alocação (C4) e o terminal do condutor |
| Acrescentar | terminal do condutor → contentor gateway (C0), `<<HTTPS>>` |
| Acrescentar | C7, C8 e C9 ↔ Kafka, `<<Kafka>>` |
| Acrescentar | C9 → MySQL operacional, `<<SQL>>` (a única linha para este nó) |
| Acrescentar | C8 → emulador de sinalização, `<<HTTP>>` |
| Acrescentar | simulador → C1, `<<HTTP>>`, nos dois sentidos: eventos para o C1 e escala pedida pelo C1 |
| Manter | C7 → MySQL simulação, `<<SQL>>`; C0 a C6 ↔ Kafka |

### 8.3. Texto da secção 7.8 (página 43)

**Novo, em substituição do segundo e do terceiro pontos e do parágrafo «Não existe nenhum caminho de saída…»:**

> - Servidor de aplicação Linux com um ambiente Docker Compose e uma rede interna, onde corre um contentor por componente (C0 a C9, com duas instâncias do C9), o intermediário Kafka e duas instâncias MySQL: a operacional, com esquemas por domínio, e a de simulação.
> - Caminhos de comunicação com o protocolo em estereótipo: «HTTPS» entre o Gestor ou o terminal do condutor e o gateway, «UDP/HTTP» entre os dispositivos e a aquisição, «Kafka» entre os componentes e o intermediário, «SQL» entre o C9 e a base operacional e entre o C7 e a base de simulação, e «HTTP» entre o C8 e os painéis de sinalização.
>
> Não existe nenhum caminho de saída do servidor para as cancelas ou para os sensores. A única saída para equipamento parte do C8 e termina nos painéis de sinalização, o que torna o RNF12 verificável no próprio diagrama. Os protocolos dos sensores reais, dos painéis e do terminal do condutor continuam por confirmar com o CCTB.

O protótipo suporta HTTPS no gateway, mas a demonstração corre em HTTP, em `localhost`. Se o relatório mostrar capturas, convém dizê-lo.

---

## 9. Legendas e numeração

### 9.1. Figuras

O M2 tem quatro figuras. Uma não tem número e as outras têm «Figura X».

| Página | Legenda atual | Legenda proposta |
|---|---|---|
| 11 | «Fluxo simplificado de aquisição, transformação e utilização dos eventos.» | Figura 1 — Fluxo simplificado de aquisição, transformação e utilização dos eventos |
| 21 | «Figura X - Integração da arquitetura lógica 4SRS…» | Figura 2 — Integração da arquitetura lógica 4SRS com a ontologia de Gémeos Digitais e o modelo DIKW |
| 39 | «Figura X - Diagrama de componentes…» | Figura 3 — Diagrama de componentes do Pentágono TwinPark (passo 5 do CRAFT) |
| 44 | «Figura X - Diagrama de implementação UML…» | Figura 4 — Diagrama de implementação UML do Pentágono TwinPark (passo 7 do CRAFT) |

Referências no texto a corrigir: página 19, «representado na Figura X» passa a «Figura 2»; página 42, «da Figura X representa» passa a «da Figura 4 representa».

### 9.2. Tabelas 4, 6 e 8

Os números em falta correspondem a três tabelas que existem mas não têm legenda. Basta legendá-las. Nenhuma outra tabela muda de número.

| Número | Secção e página | Legenda proposta |
|---|---|---|
| Tabela 4 | 4.2, página 9 | Tabela 4 — Dados de entrada e resultados produzidos |
| Tabela 6 | 4.5, página 12 | Tabela 6 — Situações de validação e sincronização |
| Tabela 8 | 6.1, página 17 | Tabela 8 — Pacotes da arquitetura lógica |

A tabela do envelope, nova na secção 6, fica entre a 5 e a 6. Para não renumerar 25 tabelas à mão, propõe-se «Tabela 5a — Envelope comum das mensagens». Com legendas automáticas no Word, pode ficar como Tabela 6 e o resto avança uma unidade; nesse caso, é preciso rever todas as referências, incluindo as deste documento.

### 9.3. Outras correções

| Página | Correção |
|---|---|
| 6 | A legenda da Tabela 1 está depois da tabela. As outras estão antes. |
| 6 | A frase «…e os níveis do modelo DIKW.» está partida pela Tabela 1. |
| 9 | Tabela 4, linha «Localização das viaturas»: trocar «Informação de posicionamento» por «Entradas e saídas, por comparação com o perímetro do terminal». O sistema não guarda posições (T10). |
| 6, 8, 9, 12 | As tabelas dos capítulos 2 a 4 não têm limites nem cabeçalho sombreado, ao contrário das do capítulo 7. Convém uniformizar. |

---

## 10. Resultados

**Justificação:** tarefas T36, T37 e T38; decisão D10.

### 10.1. Secção 7.9 (página 46), a acrescentar antes do parágrafo das limitações

> A arquitetura foi verificada com um protótipo completo, com dados fictícios. Numa medição de cinco minutos com 50 eventos por segundo, os 15 000 eventos enviados foram todos aplicados ao estado virtual, sem perdas. Entre a publicação de um evento validado e a publicação do novo estado passaram 96 ms no percentil 95, e a consulta do estado respondeu em 2,5 ms no mesmo percentil. O tempo total, desde a receção do evento, foi de 2,5 segundos. Quase todo resulta de uma escolha de desenho: a aquisição retém cada evento durante dois segundos para poder reordenar os que chegam trocados. A medição foi feita no computador de desenvolvimento e serve de referência, não de garantia para outro ambiente.
>
> Treze testes de ponta a ponta, executados sobre o sistema completo, cobrem as sete situações da Tabela 6, a recuperação do estado virtual depois de uma paragem, a sua reconstrução a partir dos eventos, a pseudonimização e exportação, o isolamento das simulações e o cenário de demonstração. Foram todos aprovados.

### 10.2. Secção 7.9, último parágrafo

**Atual:** remete para a fase seguinte «a implementação de um protótipo».

**Novo:**

> A arquitetura derivada pode ainda ser validada com o ATAM, que o artigo aponta como complementar ao CRAFT. Falta também repetir a medição de desempenho no ambiente final e cifrar o tráfego do intermediário de eventos, que no protótipo tem autenticação e permissões mas não TLS.

### 10.3. Capítulo 8 (páginas 46 e 47)

**Atual:** «o radar tecnológico reduziu a solução a seis tecnologias implementáveis na fase seguinte»; o trabalho «constitui uma base para uma futura implementação»; o trabalho futuro inclui «desenvolver um protótipo funcional».

**Novo, os dois últimos parágrafos:**

> A arquitetura foi concretizada num protótipo funcional, que cobre a monitorização, a alocação, a previsão, os indicadores e alertas, a simulação e a sinalização. Os dados usados são fictícios e os equipamentos são simulados.
>
> Como trabalho futuro, considera-se relevante ligar o sistema a sensores e a painéis reais, confirmar com o CCTB os protocolos e o acesso às escalas, avaliar a interface com utilizadores e testar o sistema com dados representativos do terminal.

Na página 46, trocar «implementáveis na fase seguinte» por «usadas no protótipo».

O resto do capítulo 8, o sumário executivo (página 4) e a secção 2.3 descrevem o Momento 2. A sua atualização depende da estrutura do próximo relatório e não está aqui.

---

## Lista de verificação

Gerada a partir de `ls cmd/` e de `scripts/criar_topicos.sh`.

| Pasta em `cmd/` | Onde está neste documento |
|---|---|
| `c0-gateway` | C0: secções 2.2, 3 e 8 |
| `c1-aquisicao` | C1: secções 2.2, 3 e 8 |
| `c2-estado-virtual` | C2: secções 2.2, 3 e 8 |
| `c3-topologia` | C3: secções 2.2, 3 e 8 |
| `c4-alocacao` | C4: secções 2.2, 3 e 8 |
| `c5-previsao` | C5: secções 2.2, 3 e 8 |
| `c6-gestao-indicadores` | C6: secções 2.2, 3 e 8 |
| `c7-simulacao` | C7: secções 2.2, 3 e 8 |
| `c8-atuacao` | C8: secções 2.2, 3 e 8 |
| `c9-acesso-dados` | C9: secções 2.2, 3 e 8 |
| `emulador-gateway` | Equipamento de ensaio: secções 2.2 e 8.2 |
| `exemplo-eco` | Não é um componente e não entra no relatório: exemplo de desenvolvimento |
| `medir-c9` | Não é um componente e não entra no relatório: mede o C9 (número citado na secção 4) |
| `medir-desempenho` | Não é um componente e não entra no relatório: mede o RNF01 (números citados na secção 10) |
| `publicar-topologia` | Não é um componente e não entra no relatório: ferramenta de desenvolvimento |
| `simulador` | Equipamento de ensaio: secções 2.2 e 8.2 |
| `verificar-infra` | Não é um componente e não entra no relatório: verifica o Kafka e o MySQL |

| Tópico | Na tabela da secção 3 |
|---|---|
| `eventos-validados` | sim |
| `anomalias` | sim |
| `escalas` | sim |
| `estado` | sim |
| `previsoes` | sim |
| `alocacoes` | sim |
| `alertas` | sim |
| `confirmacoes-atuacao` | sim |
| `comandos-gestor` | sim |
| `respostas-gestor` | sim |
| `indicadores` | sim |
| `simulacao-resultados` | sim |
| `pedidos-bd` | sim |
| `respostas-bd` | sim |
| `configuracao` | sim |
| `comandos-atuacao` | sim |
