package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Filtro é uma etapa da cadeia. Corre no seu goroutine: lê de entrada, escreve em saida e anomalias.
// A cadeia fecha saida quando o filtro termina; o filtro nunca fecha os canais que recebe.
type Filtro interface {
	Nome() string
	Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia)
}

// Cadeia liga os filtros por canais: receber → validar → deduplicar → ordenar → publicar.
// A ordem é fixa e não se salta nenhuma etapa.
type Cadeia struct {
	entrada    chan Item
	anomalias  chan mensagens.Anomalia
	filtros    []Filtro
	publicador *Publicador
	log        *slog.Logger
	capacidade int
}

// novaCadeia liga os filtros. entrada é o canal que a receção enche; quem o fecha é a receção.
func novaCadeia(entrada chan Item, capacidade int, log *slog.Logger, publicador *Publicador, filtros ...Filtro) *Cadeia {
	return &Cadeia{entrada: entrada, anomalias: make(chan mensagens.Anomalia, capacidade), filtros: filtros,
		publicador: publicador, log: log, capacidade: capacidade}
}

// Executar arranca todos os filtros e o publicador. Devolve um canal que fecha quando tudo terminou.
// Termina quando a entrada é fechada e os canais esvaziados; ctx só serve para abortar à força.
func (c *Cadeia) Executar(ctx context.Context) <-chan struct{} {
	n := len(c.filtros)
	// canais[i] é a entrada do filtro i; canais[n] é a entrada do publicador.
	canais := make([]chan Item, n+1)
	canais[0] = c.entrada
	for i := 1; i <= n; i++ {
		canais[i] = make(chan Item, c.capacidade)
	}

	var escritores, todos sync.WaitGroup
	for i, f := range c.filtros {
		escritores.Add(1)
		todos.Add(1)
		go func(i int, f Filtro) {
			defer todos.Done()
			f.Processar(ctx, canais[i], canais[i+1], c.anomalias)
			close(canais[i+1])
			escritores.Done()
			c.log.Info("filtro terminado", "filtro", f.Nome())
		}(i, f)
	}
	// Só depois de todos os filtros escreverem as suas anomalias é que o publicador pode deixar de as ler.
	go func() {
		escritores.Wait()
		close(c.anomalias)
	}()
	todos.Add(1)
	go func() {
		defer todos.Done()
		c.publicador.Processar(ctx, canais[n], c.anomalias)
	}()

	feito := make(chan struct{})
	go func() {
		todos.Wait()
		close(feito)
	}()
	return feito
}

// recebe lê o próximo item, ou devolve falso quando a entrada fecha ou o contexto é cancelado.
func recebe(ctx context.Context, entrada <-chan Item) (Item, bool) {
	select {
	case <-ctx.Done():
		return Item{}, false
	case it, ok := <-entrada:
		return it, ok
	}
}

// enviarItem põe o item na saída, a menos que o contexto tenha sido cancelado.
func enviarItem(ctx context.Context, saida chan<- Item, it Item) bool {
	select {
	case <-ctx.Done():
		return false
	case saida <- it:
		return true
	}
}

// Validador faz json.Unmarshal para EventoFisico e preenche o evento validado. Nesta tarefa não valida mais nada:
// a validação de regras é a T12. Um corpo que não lê como evento segue como anomalia JSON_INVALIDO.
type Validador struct {
	Rel relogio.Relogio
}

func (v *Validador) Nome() string { return "validador" }

func (v *Validador) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, anomalias chan<- mensagens.Anomalia) {
	for {
		it, ok := recebe(ctx, entrada)
		if !ok {
			return
		}
		agora := v.Rel.Agora()
		var ef mensagens.EventoFisico
		if err := json.Unmarshal(it.Bruto, &ef); err != nil {
			select {
			case <-ctx.Done():
				return
			case anomalias <- anomaliaJSONInvalido(it.Bruto, err, agora):
			}
			continue
		}
		it.Evento = &mensagens.EventoValidado{EventoFisico: ef, RecebidoEm: it.RecebidoEm, ValidadoEm: agora}
		if !enviarItem(ctx, saida, it) {
			return
		}
	}
}

// Passagem é um filtro de identidade: deixa passar tudo. Serve de lugar às etapas que a T12 e a T13 preenchem.
type Passagem struct {
	NomeFiltro string
}

func (p *Passagem) Nome() string { return p.NomeFiltro }

func (p *Passagem) Processar(ctx context.Context, entrada <-chan Item, saida chan<- Item, _ chan<- mensagens.Anomalia) {
	for {
		it, ok := recebe(ctx, entrada)
		if !ok {
			return
		}
		if !enviarItem(ctx, saida, it) {
			return
		}
	}
}

// origemC1 é o valor do campo origem nas anomalias que o C1 produz.
const origemC1 = "c1-aquisicao"

// anomaliaJSONInvalido monta a anomalia de um corpo que não é JSON de evento. O payload original fica tal como chegou;
// se não for JSON válido, guarda-se como string JSON (contrato de Anomalia).
func anomaliaJSONInvalido(bruto []byte, erro error, agora time.Time) mensagens.Anomalia {
	var payload json.RawMessage
	if json.Valid(bruto) {
		payload = bruto
	} else {
		payload, _ = json.Marshal(string(bruto)) // uma string serializa-se sempre
	}
	return mensagens.Anomalia{
		AnomaliaID:      mensagens.NovoID(agora),
		Motivo:          mensagens.MotivoJSONInvalido,
		Detalhe:         erro.Error(),
		Origem:          origemC1,
		PayloadOriginal: payload,
		DetetadoEm:      agora,
	}
}
