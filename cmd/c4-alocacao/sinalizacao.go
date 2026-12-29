package main

// Sinalização (T28, O2.1.3.d): o C4 diz a cada painel de cais o estado a mostrar. Só emite quando o par (estado,
// texto) muda para esse painel. Padrão outbox: o comando é gravado no C9 (PENDENTE) antes de ser publicado em
// comandos-atuacao; se o C4 cair entre gravar e publicar, a republicação (no arranque e a cada 30 s) publica-o.
// O C8 é o único que fala com os painéis e recusa o que não for um atuador SINALIZACAO ativo (RNF12); o C9 também
// recusa gravar comandos para esses atuadores.
//
// Ativa-se com SINALIZACAO_ATIVA=true (omissão false).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/alocacao"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

const (
	// grupoConfirmacoes é o grupo de consumidores das confirmações do C8.
	grupoConfirmacoes = "c4-alocacao-confirmacoes"
	// periodoRepublicar: de quanto em quanto tempo se procuram comandos por publicar.
	periodoRepublicar = 30 * time.Second
	// maxTentativas: envios de um comando que o C8 dá como FALHADO, contando o primeiro.
	maxTentativas = 3
)

// EstadoDesejado diz o que um painel mostra. Prioridade: conflito → ALERTA (com o serviço que vai chegar);
// ocupado → OCUPADO; atribuição ATIVA no horizonte → ATRIBUIDO com o servico_id; senão LIVRE.
func EstadoDesejado(ocupado bool, atribuicaoAtiva *alocacao.Reserva, emConflito bool) (mensagens.EstadoSinalizacao, string) {
	switch {
	case emConflito:
		if atribuicaoAtiva != nil {
			return mensagens.SinalAlerta, atribuicaoAtiva.ServicoID
		}
		return mensagens.SinalAlerta, ""
	case ocupado:
		return mensagens.SinalOcupado, ""
	case atribuicaoAtiva != nil:
		return mensagens.SinalAtribuido, atribuicaoAtiva.ServicoID
	default:
		return mensagens.SinalLivre, ""
	}
}

// sinal é o que um painel deve estar a mostrar.
type sinal struct {
	estado mensagens.EstadoSinalizacao
	texto  string
}

// Sinalizacao emite, republica e acompanha os comandos aos painéis.
type Sinalizacao struct {
	bd       AcessoDados
	pub      Publicador
	rel      relogio.Relogio
	log      *slog.Logger
	validade int // segundos

	mu     sync.Mutex
	ultimo map[string]sinal // atuador_id → último pedido gravado

	emitidos     *metricas.Contador
	republicados *metricas.Contador
	expirados    *metricas.Contador
	falhas       *metricas.Contador
}

// NovaSinalizacao liga as peças. validade é a validade_s dos comandos.
func NovaSinalizacao(bd AcessoDados, pub Publicador, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo, validade time.Duration) *Sinalizacao {
	return &Sinalizacao{bd: bd, pub: pub, rel: rel, log: log.With("parte", "sinalizacao"), validade: int(validade / time.Second),
		ultimo: map[string]sinal{}, emitidos: reg.Contador("comandos_sinalizacao_emitidos"),
		republicados: reg.Contador("comandos_sinalizacao_republicados"), expirados: reg.Contador("comandos_sinalizacao_expirados"),
		falhas: reg.Contador("falhas_sinalizacao")}
}

// Arrancar lê o último comando de cada painel (para não reemitir o que já foi pedido) e republica os pendentes.
// Um último comando que não chegou ao painel (FALHADO, EXPIRADO, RECUSADO) não conta: o estado volta a ser pedido.
func (s *Sinalizacao) Arrancar(ctx context.Context) error {
	var ultimos []acessobd.ComandoSinalizacao
	if err := s.bd.Executar(ctx, "alocacao.listar_ultimos_comandos", chaveBD, map[string]any{}, &ultimos); err != nil {
		return err
	}
	s.mu.Lock()
	for _, c := range ultimos {
		if c.Estado == mensagens.ComandoPendente || c.Estado == mensagens.ComandoConfirmado {
			s.ultimo[c.AtuadorID] = sinal{c.EstadoDesejado, c.Texto}
		}
	}
	s.mu.Unlock()
	return s.Republicar(ctx)
}

// Atualizar calcula o estado de cada painel ativo e emite os que mudaram. Chamado pelo Alocador com a operação
// trancada (depois do ciclo, das reações ao estado e dos comandos do Gestor).
func (s *Sinalizacao) Atualizar(ctx context.Context, mem *Memoria, agora time.Time, horizonte, horizonteConflito time.Duration) error {
	f := mem.Fotografar(agora, horizonte)
	emConflito := map[string]*alocacao.Reserva{}
	for _, c := range alocacao.DetetarConflitos(agora, horizonteConflito, f.Reservas, f.Ocupados) {
		if emConflito[c.EspacoID] == nil {
			r := c.Atribuicao
			emConflito[c.EspacoID] = &r
		}
	}
	proxima := map[string]*alocacao.Reserva{} // espaço → ATIVA no horizonte com início mais cedo
	limite := agora.Add(horizonte)
	for i := range f.Reservas {
		r := f.Reservas[i]
		if r.Estado != mensagens.AtribuicaoAtiva || !r.Fim.After(agora) || r.Inicio.After(limite) {
			continue
		}
		if p := proxima[r.EspacoID]; p == nil || r.Inicio.Before(p.Inicio) || (r.Inicio.Equal(p.Inicio) && r.AtribuicaoID < p.AtribuicaoID) {
			proxima[r.EspacoID] = &r
		}
	}
	existe := map[string]bool{}
	for _, e := range f.Espacos {
		existe[e.ID] = true
	}
	var primeiro error
	for _, at := range mem.Atuadores() {
		if !existe[at.EspacoID] {
			continue
		}
		ativa := proxima[at.EspacoID]
		causa := acessobd.CausaAtribuicao
		if c := emConflito[at.EspacoID]; c != nil {
			ativa, causa = c, acessobd.CausaAlerta
		}
		estado, texto := EstadoDesejado(f.Ocupados[at.EspacoID], ativa, emConflito[at.EspacoID] != nil)
		var ref *string
		if ativa != nil && (estado == mensagens.SinalAtribuido || estado == mensagens.SinalAlerta) {
			id := ativa.AtribuicaoID
			ref = &id
		}
		if err := s.emitir(ctx, at.AtuadorID, sinal{estado, texto}, causa, ref, agora); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

// emitir grava e publica um comando se o painel ainda não tem este pedido.
func (s *Sinalizacao) emitir(ctx context.Context, atuador string, quer sinal, causa string, ref *string, agora time.Time) error {
	s.mu.Lock()
	igual := s.ultimo[atuador] == quer
	s.mu.Unlock()
	if igual {
		return nil
	}
	var c acessobd.ComandoSinalizacao
	if err := s.bd.Executar(ctx, "alocacao.gravar_comando_sinalizacao", chaveBD, acessobd.GravarComandoSinalizacaoParams{
		AtuadorID: atuador, EstadoDesejado: quer.estado, CausaTipo: causa, CausaRef: ref, EmitidoEm: agora, ValidadeS: s.validade}, &c); err != nil {
		s.falhas.Inc()
		return fmt.Errorf("gravar comando para %s: %w", atuador, err)
	}
	s.mu.Lock()
	s.ultimo[atuador] = quer
	s.mu.Unlock()
	s.emitidos.Inc()
	s.log.Info("comando de sinalização", "atuador", atuador, "estado", quer.estado, "texto", quer.texto, "versao", c.Versao)
	// Gravado: se publicar falhar, a republicação trata dele.
	if err := s.publicar(ctx, c); err != nil {
		s.falhas.Inc()
		s.log.Warn("comando gravado mas por publicar; fica para a republicação", "comando", c.ComandoID, "erro", err)
	}
	return nil
}

// publicar envia o comando ao C8 e regista a publicação no C9.
func (s *Sinalizacao) publicar(ctx context.Context, c acessobd.ComandoSinalizacao) error {
	if _, err := s.pub.Publicar(ctx, mensagens.TopicoComandosAtuacao, c.AtuadorID, mensagens.TipoComandoAtuacao, c.Comando()); err != nil {
		return err
	}
	return s.bd.Executar(ctx, "alocacao.marcar_comando_publicado", chaveBD,
		acessobd.MarcarComandoPublicadoParams{ComandoID: c.ComandoID, Agora: s.rel.Agora()}, nil)
}

// Republicar trata os comandos PENDENTE por publicar ou sem confirmação há mais do que a validade:
//   - a última versão do painel, ainda válida → publica de novo;
//   - a última versão, já fora da validade → EXPIRADO, e o estado do painel volta a ser pedido com uma versão nova;
//   - uma versão antiga, fora da validade → EXPIRADO (nunca se republica uma versão antiga).
func (s *Sinalizacao) Republicar(ctx context.Context) error {
	agora := s.rel.Agora()
	var pendentes []acessobd.ComandoSinalizacao
	if err := s.bd.Executar(ctx, "alocacao.listar_comandos_pendentes", chaveBD, acessobd.ListarComandosPendentesParams{Agora: agora}, &pendentes); err != nil {
		return err
	}
	var primeiro error
	guardar := func(err error) {
		if err != nil && primeiro == nil {
			primeiro = err
		}
	}
	for _, c := range pendentes {
		expirou := c.EmitidoEm.Add(time.Duration(c.ValidadeS) * time.Second).Before(agora)
		switch {
		case expirou:
			err := s.bd.Executar(ctx, "alocacao.marcar_comando_expirado", chaveBD, acessobd.MarcarComandoExpiradoParams{ComandoID: c.ComandoID}, nil)
			if err != nil && !errors.Is(err, acessobd.ErrConflito) {
				guardar(err)
				continue
			}
			s.expirados.Inc()
			if c.MaisRecente {
				s.mu.Lock()
				delete(s.ultimo, c.AtuadorID)
				s.mu.Unlock()
			}
			s.log.Info("comando de sinalização expirado", "comando", c.ComandoID, "mais_recente", c.MaisRecente)
		case c.MaisRecente:
			if err := s.publicar(ctx, c); err != nil {
				guardar(err)
				continue
			}
			s.republicados.Inc()
			s.log.Info("comando de sinalização republicado", "comando", c.ComandoID)
		}
	}
	return primeiro
}

// TratarConfirmacao aplica uma confirmação do C8. Mal formada → descartada. Confirmações de versões antigas são
// ignoradas pelo C9. FALHADO dentro da validade e com tentativas por gastar → reenvio.
func (s *Sinalizacao) TratarConfirmacao(ctx context.Context, env mensagens.Envelope) error {
	var c mensagens.ConfirmacaoAtuacao
	if err := mensagens.Desembrulhar(env, mensagens.TipoConfirmacaoAtuacao, &c); err != nil {
		s.log.Warn("confirmação de atuação ignorada", "erro", err)
		return kafka.ErrDescartar
	}
	var r acessobd.ComandoAtualizado
	if err := s.bd.Executar(ctx, "alocacao.atualizar_comando", chaveBD, acessobd.AtualizarComandoParams{ComandoID: c.ComandoID,
		Versao: c.Versao, Resultado: c.Resultado, EstadoLido: c.EstadoLido, LatenciaMs: c.LatenciaMs, ConfirmadoEm: c.ConfirmadoEm,
		MaxTentativas: maxTentativas}, &r); err != nil {
		if errors.Is(err, acessobd.ErrInvalido) {
			s.log.Warn("confirmação de atuação recusada pelo C9", "comando", c.ComandoID, "erro", err)
			return kafka.ErrDescartar
		}
		return err
	}
	switch {
	case !r.Aplicada:
		s.log.Info("confirmação ignorada (versão antiga ou já decidida)", "comando", c.ComandoID, "resultado", c.Resultado)
	case r.Reenviar && r.Comando != nil:
		s.log.Warn("painel falhou; nova tentativa", "comando", c.ComandoID, "tentativas", r.Comando.Tentativas, "erro", c.Erro)
		if err := s.publicar(ctx, *r.Comando); err != nil {
			s.log.Warn("reenvio por publicar; fica para a republicação", "comando", c.ComandoID, "erro", err)
		}
	case c.Resultado != mensagens.ComandoConfirmado:
		s.log.Warn("comando de sinalização sem sucesso", "comando", c.ComandoID, "resultado", c.Resultado, "erro", c.Erro)
	}
	return nil
}

// ExecutarRepublicacao republica a cada periodoRepublicar até o contexto terminar.
func (s *Sinalizacao) ExecutarRepublicacao(ctx context.Context) error {
	t := s.rel.NovoTicker(periodoRepublicar)
	defer t.Parar()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C():
			if err := s.Republicar(ctx); err != nil && !errors.Is(err, context.Canceled) {
				s.log.Warn("republicação de comandos com falhas", "erro", err)
			}
		}
	}
}
