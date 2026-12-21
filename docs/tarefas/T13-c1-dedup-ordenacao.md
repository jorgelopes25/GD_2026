# T13 — C1: deduplicação e ordenação

> Lê primeiro: [00-CONTEXTO-AGENTE.md](00-CONTEXTO-AGENTE.md)

| Prioridade | Tamanho | Depende de | Componente | RNF |
|---|---|---|---|---|
| MVP | M | T11 (T12 não é obrigatória) | C1 | RNF02 |

## Objetivo
Descartar eventos repetidos e publicar os eventos de cada espaço **por ordem de `timestamp`**, com uma janela curta de reordenação. Situações da Tabela 4.5: "evento duplicado" e "evento fora de sequência".

## Ficheiros
```
cmd/c1-aquisicao/deduplicador.go (+ _test)
cmd/c1-aquisicao/ordenador.go (+ _test)
```

## Especificação

### Deduplicador
```go
type Deduplicador struct{ ... }                         // mapa evento_id → expira_em + fila por ordem de expiração
func NovoDeduplicador(ttl time.Duration, max int, r relogio.Relogio) *Deduplicador
func (d *Deduplicador) Visto(eventoID string) bool      // true se já visto dentro do TTL; caso contrário regista e devolve false
```
- `TTL_DEDUP` (10m), `MAX_DEDUP` (200 000 entradas; acima disso remove as mais antigas).
- Duplicado → **não** segue na cadeia; publica anomalia `DUPLICADO` (para rastreabilidade) e incrementa `duplicados`.
- Nota no código: esta é a primeira barreira; a garantia definitiva é a chave primária `estado_virtual.evento_processado.evento_id` (C2), que apanha duplicados depois de um reinício do C1.

### Ordenador (*buffer* de reordenação por espaço)
```go
type Ordenador struct{ ... }
func NovoOrdenador(janela time.Duration, r relogio.Relogio) *Ordenador
// Adicionar guarda o evento no buffer do seu espaço. Se o timestamp for anterior ao último já publicado desse espaço,
// devolve uma anomalia FORA_DE_SEQUENCIA e não guarda.
func (o *Ordenador) Adicionar(ev mensagens.EventoValidado) *mensagens.Anomalia
// Libertar devolve, por ordem (timestamp, evento_id), os eventos com recebido_em <= agora - janela, e atualiza o último publicado.
func (o *Ordenador) Libertar(agora time.Time) []mensagens.EventoValidado
func (o *Ordenador) LibertarTudo() []mensagens.EventoValidado   // na paragem
```
- `JANELA_ORDENACAO` (2s). O filtro chama `Libertar` a cada `janela/4` (ticker do relógio) e envia os eventos para o publicador.
- Empates de `timestamp`: desempate por `evento_id`.
- O "último publicado" por espaço é só memória: depois de um reinício do C1, a proteção contra atrasados é a regra do C2 (ignora eventos mais antigos do que `ultimo_evento_em`).

## Testes
- Mesmo `evento_id` duas vezes → uma passa, outra vira `DUPLICADO`; depois do TTL volta a passar.
- Eventos do CAIS01 chegam com timestamps 3, 1, 2 dentro da janela → saem 1, 2, 3.
- Evento com timestamp 1 chega depois de o 3 ter sido libertado → `FORA_DE_SEQUENCIA`.
- Espaços diferentes não se bloqueiam (o CAIS02 sai mesmo que o CAIS01 tenha eventos à espera).
- Usa `relogio.Falso` em todos os testes (sem `time.Sleep`).

## Verificação
```bash
go test ./cmd/c1-aquisicao/... -run 'Dedup|Orden' -race -v
# com o simulador (T08), se existir:
go run ./cmd/simulador --cenario cenarios/demo.json &
bash scripts/kafka.sh ler eventos-validados > /tmp/ev.txt   # Ctrl+C após 1 min
# verificar: por cada espaço, timestamps não decrescentes e evento_id sem repetições
```
