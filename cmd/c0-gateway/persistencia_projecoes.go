package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const (
	// periodoPersistencia e maxLote: o lote vai para o C9 a cada segundo ou quando junta 200 alterações.
	periodoPersistencia = time.Second
	maxLote             = 200
	// periodoLimpeza: de hora a hora saem as atribuições terminadas e os alertas resolvidos há mais de 24 h.
	periodoLimpeza = time.Hour
	// chaveLeitura ordena no C9 as escritas do modelo de leitura (o C0 é o único escritor).
	chaveLeitura = "leitura"
)

// pendente é uma alteração à espera de ir para o C9; seq distingue-a de uma mais recente da mesma chave.
type pendente struct {
	proj acessobd.Projecao
	seq  uint64
}

// Persistencia guarda as projeções no C9 (leitura.aplicar_projecoes), em lote, com as posições dos tópicos na
// mesma transação: no arranque, as projeções e as posições lidas do C9 estão sempre de acordo. Se o C9 falhar,
// as alterações ficam pendentes e vão na volta seguinte; a memória continua a servir as leituras (RNF03).
type Persistencia struct {
	bd  AcessoDados
	rel relogio.Relogio
	log *slog.Logger

	mu        sync.Mutex
	seq       uint64
	pendentes map[string]pendente               // "tipo|chave" → última alteração
	posicoes  map[string]acessobd.PosicaoTopico // "topico|particao" → última posição tratada
	posSeq    map[string]uint64
	cheio     chan struct{}
	emFalha   bool

	lotes  *metricas.Contador
	falhas *metricas.Contador
}

// NovaPersistencia cria a persistência sem nada pendente.
func NovaPersistencia(bd AcessoDados, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo) *Persistencia {
	return &Persistencia{bd: bd, rel: rel, log: log.With("parte", "persistencia_projecoes"),
		pendentes: map[string]pendente{}, posicoes: map[string]acessobd.PosicaoTopico{}, posSeq: map[string]uint64{},
		cheio:  make(chan struct{}, 1),
		lotes:  reg.Contador("lotes_projecoes"),
		falhas: reg.Contador("falhas_persistencia_projecoes"),
	}
}

// Registar junta uma alteração (pode ser nil: só a posição avança) e a posição da mensagem que a originou.
func (p *Persistencia) Registar(a *Alteracao, m kafka.Mensagem) {
	p.mu.Lock()
	p.seq++
	if a != nil {
		dados := a.Dados
		if a.Remover {
			dados = nil
		}
		p.pendentes[a.Tipo+"|"+a.Chave] = pendente{seq: p.seq, proj: acessobd.Projecao{
			Tipo: a.Tipo, Chave: a.Chave, Dados: dados, Remover: a.Remover, AtualizadoEm: a.AtualizadoEm}}
	}
	if m.Topico != "" {
		k := fmt.Sprintf("%s|%d", m.Topico, m.Particao)
		if atual, ok := p.posicoes[k]; !ok || m.Posicao > atual.Posicao {
			p.posicoes[k] = acessobd.PosicaoTopico{Topico: m.Topico, Particao: m.Particao, Posicao: m.Posicao}
			p.posSeq[k] = p.seq
		}
	}
	n := len(p.pendentes)
	p.mu.Unlock()
	if n >= maxLote {
		select {
		case p.cheio <- struct{}{}:
		default:
		}
	}
}

// Pendentes diz quantas alterações ainda não foram para o C9.
func (p *Persistencia) Pendentes() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.pendentes)
}

// Despejar manda tudo o que está pendente para o C9 numa transação. Em caso de falha não perde nada.
func (p *Persistencia) Despejar(ctx context.Context) error {
	p.mu.Lock()
	if len(p.pendentes) == 0 && len(p.posSeq) == 0 {
		p.mu.Unlock()
		return nil
	}
	ate := p.seq
	params := acessobd.AplicarProjecoesParams{Projecoes: []acessobd.Projecao{}, Posicoes: []acessobd.PosicaoTopico{}}
	for _, pe := range p.pendentes {
		params.Projecoes = append(params.Projecoes, pe.proj)
	}
	for k := range p.posSeq {
		params.Posicoes = append(params.Posicoes, p.posicoes[k])
	}
	p.mu.Unlock()

	err := p.bd.Executar(ctx, "leitura.aplicar_projecoes", chaveLeitura, params, nil)

	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		p.falhas.Inc()
		if !p.emFalha {
			p.log.Warn("projeções não persistidas; ficam em memória e vão na próxima volta", "pendentes", len(p.pendentes), "erro", err)
		}
		p.emFalha = true
		return err
	}
	if p.emFalha {
		p.log.Info("persistência das projeções recuperada", "gravadas", len(params.Projecoes))
	}
	p.emFalha = false
	p.lotes.Inc()
	// Só sai o que foi gravado: uma alteração mais recente da mesma chave, chegada durante a gravação, fica.
	for k, pe := range p.pendentes {
		if pe.seq <= ate {
			delete(p.pendentes, k)
		}
	}
	for k, s := range p.posSeq {
		if s <= ate {
			delete(p.posSeq, k)
		}
	}
	return nil
}

// Executar despeja a cada segundo, ou antes se o lote encher, até o contexto terminar; no fim tenta um último
// despejo, para um reinício limpo não reler o que já foi tratado.
func (p *Persistencia) Executar(ctx context.Context) error {
	ticker := p.rel.NovoTicker(periodoPersistencia)
	defer ticker.Parar()
	for {
		select {
		case <-ctx.Done():
			fim, cancelar := context.WithTimeout(context.Background(), 3*time.Second)
			p.Despejar(fim)
			cancelar()
			return ctx.Err()
		case <-ticker.C():
		case <-p.cheio:
		}
		if err := p.Despejar(ctx); err != nil && errors.Is(err, context.Canceled) {
			return err
		}
	}
}

// ModeloLeitura junta as projeções, a persistência e o SSE: é o tratador do consumidor dos tópicos de resultado.
type ModeloLeitura struct {
	proj    *Projecoes
	pers    *Persistencia
	difusor *Difusor
	rel     relogio.Relogio
	log     *slog.Logger

	ignoradas *metricas.Contador
}

// Tratar aplica a mensagem; se a projeção mudou, difunde-a e junta-a ao lote. A posição avança sempre, também
// para mensagens sem efeito, ilegíveis ou que não alimentam nenhuma projeção (não há nada a repetir nelas).
func (ml *ModeloLeitura) Tratar(_ context.Context, m kafka.Mensagem) error {
	a, mudou, err := ml.proj.Aplicar(m)
	switch {
	case errors.Is(err, errIgnorada):
		ml.pers.Registar(nil, m)
		return nil
	case err != nil:
		ml.ignoradas.Inc()
		ml.log.Warn("mensagem sem projeção possível; ignorada", "erro", err)
		ml.pers.Registar(nil, m)
		return nil
	}
	if !mudou {
		ml.pers.Registar(nil, m)
		return nil
	}
	ml.difundir(a)
	ml.pers.Registar(&a, m)
	return nil
}

// difundir envia a alteração aos browsers: os dados, ou {"chave", "removido": true} numa remoção.
func (ml *ModeloLeitura) difundir(a Alteracao) {
	if a.Remover {
		ml.difusor.Publicar(a.Tipo, map[string]any{"chave": a.Chave, "removido": true})
		return
	}
	ml.difusor.Publicar(a.Tipo, a.Dados)
}

// Limpar retira o que terminou há mais de 24 h: sai da memória, do C9 e dos browsers.
func (ml *ModeloLeitura) Limpar() int {
	fora := ml.proj.Expirar(ml.rel.Agora().Add(-retencaoTerminadas))
	for i := range fora {
		ml.difundir(fora[i])
		ml.pers.Registar(&fora[i], kafka.Mensagem{})
	}
	if len(fora) > 0 {
		ml.log.Info("projeções terminadas há mais de 24 h retiradas", "n", len(fora))
	}
	return len(fora)
}

// ExecutarLimpeza limpa de hora a hora.
func (ml *ModeloLeitura) ExecutarLimpeza(ctx context.Context) error {
	ticker := ml.rel.NovoTicker(periodoLimpeza)
	defer ticker.Parar()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
			ml.Limpar()
		}
	}
}

// CarregarDoC9 repõe a memória a partir de leitura.carregar e devolve as posições dos tópicos de resultado. Se
// a projeção ESPACO vier vazia (primeira vez, ou projeção apagada), devolve posições vazias: tudo desde o início.
func CarregarDoC9(ctx context.Context, bd AcessoDados, proj *Projecoes) (map[string]map[int32]int64, int, error) {
	var r acessobd.CarregarResultado
	if err := bd.Executar(ctx, "leitura.carregar", chaveLeitura, acessobd.CarregarParams{Tipos: tiposProjecao}, &r); err != nil {
		return nil, 0, err
	}
	for _, pr := range r.Projecoes {
		proj.Carregar(pr.Tipo, pr.Chave, pr.Dados, pr.AtualizadoEm)
	}
	pos := map[string]map[int32]int64{}
	if proj.Quantos(projEspaco) == 0 {
		return pos, len(r.Projecoes), nil
	}
	consumidos := map[string]bool{}
	for _, t := range topicosProjecao {
		consumidos[t] = true
	}
	for _, p := range r.Posicoes {
		if !consumidos[p.Topico] {
			continue
		}
		if pos[p.Topico] == nil {
			pos[p.Topico] = map[int32]int64{}
		}
		pos[p.Topico][p.Particao] = p.Posicao
	}
	return pos, len(r.Projecoes), nil
}
