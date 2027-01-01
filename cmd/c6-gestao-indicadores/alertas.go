package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// grupoAlertas: as regras EVENTO veem cada mensagem uma vez. Um grupo novo começa no fim dos tópicos (não se
// reavalia a história toda); depois de um reinício, continua onde ficou.
const grupoAlertas = "c6-alertas"

// topicosAlertas são os tópicos de onde vêm os acontecimentos das regras EVENTO.
var topicosAlertas = []string{mensagens.TopicoAlocacoes, mensagens.TopicoPrevisoes, mensagens.TopicoEstado,
	mensagens.TopicoAnomalias, mensagens.TopicoEscalas}

// chaveBDAlertas ordena no C9 as operações sobre regras e alertas.
const chaveBDAlertas = "alertas"

// Alertas guarda as regras (última versão) e os alertas abertos, e trata o ciclo de vida: ATIVO → RECONHECIDO →
// RESOLVIDO (ou ATIVO → RESOLVIDO). Os acontecimentos, o ciclo de indicadores e os comandos do Gestor chegam de
// goroutines diferentes: tudo passa pelo mutex, um de cada vez, incluindo as chamadas ao C9 (o ritmo é baixo).
type Alertas struct {
	mu  sync.Mutex
	bd  AcessoDados
	pub Publicador
	rel relogio.Relogio
	log *slog.Logger

	regras      map[string]acessobd.RegraAlerta
	abertos     map[Chave]mensagens.Alerta
	desde       map[Chave]time.Time         // regras LIMIAR: desde quando a condição se verifica
	porPublicar map[string]mensagens.Alerta // mudanças gravadas no C9 e ainda não publicadas, por alerta_id

	emitidos   *metricas.Contador
	resolvidos *metricas.Contador
}

// NovosAlertas liga os alertas ao C9 e ao produtor. Carregar tem de correr antes de os usar.
func NovosAlertas(bd AcessoDados, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo) *Alertas {
	return &Alertas{bd: bd, pub: pub, rel: rel, log: log.With("parte", "alertas"),
		regras: map[string]acessobd.RegraAlerta{}, abertos: map[Chave]mensagens.Alerta{}, desde: map[Chave]time.Time{},
		porPublicar: map[string]mensagens.Alerta{}, emitidos: reg.Contador("alertas_emitidos"), resolvidos: reg.Contador("alertas_resolvidos")}
}

// Carregar lê do C9 as regras na última versão e os alertas abertos (depois de um reinício, não se repetem).
func (a *Alertas) Carregar(ctx context.Context) error {
	var regras []acessobd.RegraAlerta
	if err := a.bd.Executar(ctx, "indicadores.listar_regras", chaveBDAlertas, struct{}{}, &regras); err != nil {
		return fmt.Errorf("carregar regras: %w", err)
	}
	var abertos []mensagens.Alerta
	if err := a.bd.Executar(ctx, "indicadores.listar_alertas_abertos", chaveBDAlertas, struct{}{}, &abertos); err != nil {
		return fmt.Errorf("carregar alertas abertos: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range regras {
		a.regras[r.RegraID] = r
	}
	for _, al := range abertos {
		a.abertos[Chave{al.RegraID, al.Referencia}] = al
	}
	a.log.Info("regras e alertas carregados", "regras", len(regras), "abertos", len(abertos))
	return nil
}

// Tratar é o tratador do consumidor dos acontecimentos. Uma mensagem ilegível é saltada; uma falha do C9 ou do
// produtor volta ao consumidor, que repete (o que já ficou feito não se repete: o alerta já está aberto).
func (a *Alertas) Tratar(ctx context.Context, m kafka.Mensagem) error {
	acs, err := AcontecimentosDe(m.Topico, m.Envelope)
	if err != nil {
		return fmt.Errorf("%w: %s em %d@%d: %v", kafka.ErrDescartar, m.Topico, m.Particao, m.Posicao, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.publicarPendentes(ctx); err != nil {
		return err
	}
	for _, ac := range acs {
		if ac.Resolve {
			for _, id := range RegrasComMetrica(a.regras, ac.Metrica) {
				if err := a.resolver(ctx, Chave{id, ac.Referencia}); err != nil {
					return err
				}
			}
			continue
		}
		for _, r := range RegrasEvento(a.regras, ac) {
			if err := a.disparar(ctx, Disparo{Regra: r, Referencia: ac.Referencia, Titulo: ac.Titulo, Descricao: ac.Descricao}); err != nil {
				return err
			}
		}
	}
	return nil
}

// AvaliarIndicadores corre as regras LIMIAR no fim de um ciclo de indicadores: abre os alertas das condições que
// se verificam há duracao_s e resolve os das que deixaram de se verificar (ou cuja regra foi desativada).
func (a *Alertas) AvaliarIndicadores(ctx context.Context, inds []mensagens.Indicador) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.publicarPendentes(ctx); err != nil {
		return err
	}
	var primeiro error
	guardar := func(err error) {
		if err != nil && primeiro == nil {
			primeiro = err
		}
	}
	for _, d := range AvaliarLimiares(a.regras, inds, a.desde, a.rel.Agora()) {
		guardar(a.disparar(ctx, d))
	}
	for _, k := range a.chavesAbertas() {
		r, conhecida := a.regras[k.RegraID]
		if conhecida && r.Tipo != acessobd.RegraLimiar {
			continue
		}
		if _, verifica := a.desde[k]; !verifica {
			guardar(a.resolver(ctx, k))
		}
	}
	return primeiro
}

// disparar abre um alerta para a condição, se ainda não há um aberto. Com o mutex.
func (a *Alertas) disparar(ctx context.Context, d Disparo) error {
	k := Chave{d.Regra.RegraID, d.Referencia}
	if _, aberto := a.abertos[k]; aberto {
		return nil
	}
	agora := a.rel.Agora().UTC().Truncate(time.Millisecond)
	al := mensagens.Alerta{AlertaID: mensagens.NovoID(agora), RegraID: d.Regra.RegraID, RegraVersao: d.Regra.Versao,
		Severidade: d.Regra.Severidade, Referencia: cortar(d.Referencia, 100), Titulo: cortar(d.Titulo, 150),
		Descricao: cortar(d.Descricao, 500), Estado: mensagens.AlertaAtivo, EmitidoEm: agora, AlteradoEm: agora}
	if al.Titulo == "" {
		al.Titulo = cortar(d.Regra.Nome, 150)
	}
	if err := a.bd.Executar(ctx, "indicadores.gravar_alerta", chaveBDAlertas, al, nil); err != nil {
		return fmt.Errorf("gravar alerta %s %s: %w", k.RegraID, k.Referencia, err)
	}
	a.abertos[k] = al
	a.porPublicar[al.AlertaID] = al
	a.emitidos.Inc()
	a.log.Info("alerta emitido", "regra", k.RegraID, "referencia", k.Referencia, "severidade", al.Severidade, "titulo", al.Titulo)
	return a.publicar(ctx, al)
}

// resolver fecha o alerta aberto da condição, se houver. Com o mutex.
func (a *Alertas) resolver(ctx context.Context, k Chave) error {
	al, aberto := a.abertos[k]
	if !aberto {
		return nil
	}
	agora := a.rel.Agora().UTC().Truncate(time.Millisecond)
	var depois mensagens.Alerta
	err := a.bd.Executar(ctx, "indicadores.atualizar_alerta", chaveBDAlertas, acessobd.AtualizarAlertaParams{
		AlertaID: al.AlertaID, DeEstado: al.Estado, Estado: mensagens.AlertaResolvido, Em: agora}, &depois)
	switch {
	case errors.Is(err, acessobd.ErrConflito), errors.Is(err, acessobd.ErrNaoEncontrado):
		// Mudou noutro lado (ou desapareceu): a memória estava desatualizada. Esquece-o sem publicar.
		a.log.Warn("alerta já não estava aberto no registo", "alerta_id", al.AlertaID, "erro", err)
		delete(a.abertos, k)
		return nil
	case err != nil:
		return fmt.Errorf("resolver alerta %s: %w", al.AlertaID, err)
	}
	delete(a.abertos, k)
	a.porPublicar[depois.AlertaID] = depois
	a.resolvidos.Inc()
	a.log.Info("alerta resolvido", "regra", k.RegraID, "referencia", k.Referencia, "alerta_id", al.AlertaID)
	return a.publicar(ctx, depois)
}

// Reconhecer passa um alerta ATIVO a RECONHECIDO, com o utilizador e a hora. Os erros do C9 voltam como vieram
// (CONFLITO se já não estava ATIVO, NAO_ENCONTRADO se não existe).
func (a *Alertas) Reconhecer(ctx context.Context, alertaID, utilizador string) (mensagens.Alerta, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	agora := a.rel.Agora().UTC().Truncate(time.Millisecond)
	var depois mensagens.Alerta
	if err := a.bd.Executar(ctx, "indicadores.atualizar_alerta", chaveBDAlertas, acessobd.AtualizarAlertaParams{
		AlertaID: alertaID, DeEstado: mensagens.AlertaAtivo, Estado: mensagens.AlertaReconhecido,
		ReconhecidoPor: &utilizador, Em: agora}, &depois); err != nil {
		return mensagens.Alerta{}, err
	}
	k := Chave{depois.RegraID, depois.Referencia}
	if al, ok := a.abertos[k]; ok && al.AlertaID == depois.AlertaID {
		a.abertos[k] = depois
	}
	a.porPublicar[depois.AlertaID] = depois
	a.log.Info("alerta reconhecido", "alerta_id", alertaID, "utilizador", utilizador)
	if err := a.publicar(ctx, depois); err != nil {
		a.log.Warn("reconhecimento por publicar; fica para a próxima mensagem", "alerta_id", alertaID, "erro", err)
	}
	return depois, nil
}

// GravarRegra grava a versão seguinte de uma regra no C9 e passa a usá-la logo (próxima mensagem, próximo ciclo).
func (a *Alertas) GravarRegra(ctx context.Context, p acessobd.GravarRegraParams) (acessobd.RegraAlerta, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var r acessobd.RegraAlerta
	if err := a.bd.Executar(ctx, "indicadores.gravar_regra", chaveBDAlertas, p, &r); err != nil {
		return r, err
	}
	a.regras[r.RegraID] = r
	a.log.Info("regra gravada", "regra", r.RegraID, "versao", r.Versao, "ativa", r.Ativa, "utilizador", p.Utilizador)
	return r, nil
}

// publicar publica o estado atual de um alerta. Com o mutex.
func (a *Alertas) publicar(ctx context.Context, al mensagens.Alerta) error {
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoAlertas, al.AlertaID, mensagens.TipoAlerta, al); err != nil {
		return fmt.Errorf("publicar alerta %s: %w", al.AlertaID, err)
	}
	delete(a.porPublicar, al.AlertaID)
	return nil
}

// publicarPendentes publica, pela ordem em que aconteceram, as mudanças que ficaram por publicar (o produtor
// falhou depois de o C9 as gravar). Com o mutex.
func (a *Alertas) publicarPendentes(ctx context.Context) error {
	if len(a.porPublicar) == 0 {
		return nil
	}
	pendentes := make([]mensagens.Alerta, 0, len(a.porPublicar))
	for _, al := range a.porPublicar {
		pendentes = append(pendentes, al)
	}
	sort.Slice(pendentes, func(i, j int) bool { return pendentes[i].AlteradoEm.Before(pendentes[j].AlteradoEm) })
	for _, al := range pendentes {
		if err := a.publicar(ctx, al); err != nil {
			return err
		}
	}
	return nil
}

func (a *Alertas) chavesAbertas() []Chave {
	ks := make([]Chave, 0, len(a.abertos))
	for k := range a.abertos {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool {
		if ks[i].RegraID != ks[j].RegraID {
			return ks[i].RegraID < ks[j].RegraID
		}
		return ks[i].Referencia < ks[j].Referencia
	})
	return ks
}

// Abertos devolve uma cópia dos alertas abertos (para os testes e o log de arranque).
func (a *Alertas) Abertos() []mensagens.Alerta {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]mensagens.Alerta, 0, len(a.abertos))
	for _, k := range a.chavesAbertas() {
		out = append(out, a.abertos[k])
	}
	return out
}

// cortar limita um texto a n caracteres, sem partir UTF-8.
func cortar(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
