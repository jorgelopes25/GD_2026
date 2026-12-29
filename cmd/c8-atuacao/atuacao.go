package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// Publicador publica mensagens no Kafka. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// Gateway envia um comando aos painéis. O Enviador cumpre-o; os testes usam um falso.
type Gateway interface {
	Enviar(ctx context.Context, cmd mensagens.ComandoAtuacao) (mensagens.EstadoSinalizacao, time.Duration, error)
}

// Atuacao trata os comandos do C4: guarda RNF12, versões, validade, envio e confirmação.
type Atuacao struct {
	pub Publicador
	gw  Gateway
	rel relogio.Relogio
	log *slog.Logger

	mu        sync.Mutex
	atuadores map[string]mensagens.Atuador
	versoes   map[string]int                          // atuador → versão de configuração aplicada
	aplicada  map[string]mensagens.ConfirmacaoAtuacao // atuador → confirmação da última versão aplicada

	enviados  *metricas.Contador
	recusados *metricas.Contador
	expirados *metricas.Contador
	falhados  *metricas.Contador
	latencia  *metricas.Latencia
}

// NovaAtuacao liga as peças.
func NovaAtuacao(pub Publicador, gw Gateway, rel relogio.Relogio, log *slog.Logger, reg *metricas.Registo) *Atuacao {
	return &Atuacao{pub: pub, gw: gw, rel: rel, log: log, atuadores: map[string]mensagens.Atuador{}, versoes: map[string]int{},
		aplicada: map[string]mensagens.ConfirmacaoAtuacao{},
		enviados: reg.Contador("comandos_enviados"), recusados: reg.Contador("recusados"), expirados: reg.Contador("comandos_expirados"),
		falhados: reg.Contador("comandos_falhados"), latencia: reg.Latencia("latencia_atuacao")}
}

// AplicarConfiguracao acompanha os atuadores da topologia (versões antigas ignoradas). Um atuador que não se lê como
// SINALIZACAO válido sai da memória: para a guarda passa a ser desconhecido.
func (a *Atuacao) AplicarConfiguracao(env mensagens.Envelope) error {
	var e mensagens.ElementoConfiguracao
	if err := mensagens.Desembrulhar(env, mensagens.TipoElementoConfiguracao, &e); err != nil {
		return err
	}
	if e.Tipo != mensagens.ElementoAtuador {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if v, ok := a.versoes[e.ID]; ok && e.Versao <= v {
		return nil
	}
	a.versoes[e.ID] = e.Versao
	if e.Removido {
		delete(a.atuadores, e.ID)
		return nil
	}
	at, err := e.Atuador()
	if err != nil {
		delete(a.atuadores, e.ID)
		return err
	}
	a.atuadores[at.AtuadorID] = at
	return nil
}

// TratarComando aplica um comando de comandos-atuacao. Devolve erro só quando a confirmação não pôde ser
// publicada (o consumidor repete a mensagem).
//  1. Guarda RNF12 → RECUSADO, sem envio.
//  2. Versão menor do que a última aplicada → ignorada; igual → a confirmação dessa versão é publicada de novo
//     (o C4 republica quando não viu a confirmação), sem reenviar.
//  3. Fora da validade → EXPIRADO.
//  4. Envio ao gateway → CONFIRMADO (estado lido, latência) ou FALHADO (erro).
func (a *Atuacao) TratarComando(ctx context.Context, env mensagens.Envelope) error {
	var cmd mensagens.ComandoAtuacao
	if err := mensagens.Desembrulhar(env, mensagens.TipoComandoAtuacao, &cmd); err != nil {
		a.log.Warn("comando de atuação ilegível; descartado", "erro", err)
		return kafka.ErrDescartar
	}
	if cmd.ComandoID == "" || cmd.AtuadorID == "" || cmd.Versao < 1 {
		a.log.Warn("comando de atuação sem identificação; descartado", "comando", cmd.ComandoID, "atuador", cmd.AtuadorID)
		return kafka.ErrDescartar
	}
	agora := a.rel.Agora()
	conf := mensagens.ConfirmacaoAtuacao{ComandoID: cmd.ComandoID, AtuadorID: cmd.AtuadorID, Versao: cmd.Versao, ConfirmadoEm: agora}

	a.mu.Lock()
	ok, motivo := Permitido(cmd, a.atuadores)
	if ok && cmd.Validar() != nil {
		ok, motivo = false, "comando inválido: "+cmd.Validar().Error()
	}
	anterior, temAnterior := a.aplicada[cmd.AtuadorID]
	a.mu.Unlock()

	switch {
	case !ok:
		a.recusados.Inc()
		a.log.Warn("comando recusado (RNF12)", "comando", cmd.ComandoID, "atuador", cmd.AtuadorID, "motivo", motivo)
		conf.Resultado, conf.Erro = mensagens.ComandoRecusado, motivo
		return a.confirmar(ctx, conf)
	case temAnterior && cmd.Versao < anterior.Versao:
		a.log.Info("versão antiga ignorada", "comando", cmd.ComandoID, "aplicada", anterior.Versao)
		return nil
	case temAnterior && cmd.Versao == anterior.Versao:
		a.log.Info("versão já aplicada; confirmação repetida", "comando", cmd.ComandoID)
		return a.confirmar(ctx, anterior)
	case cmd.EmitidoEm.Add(time.Duration(cmd.ValidadeS) * time.Second).Before(agora):
		a.expirados.Inc()
		a.log.Info("comando expirado", "comando", cmd.ComandoID, "emitido_em", cmd.EmitidoEm)
		conf.Resultado, conf.Erro = mensagens.ComandoExpirado, "validade passou antes do envio"
		return a.confirmar(ctx, conf)
	}

	lido, latencia, err := a.gw.Enviar(ctx, cmd)
	conf.ConfirmadoEm = a.rel.Agora()
	conf.LatenciaMs = int(latencia / time.Millisecond)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		a.falhados.Inc()
		a.log.Warn("envio ao painel falhou", "comando", cmd.ComandoID, "erro", err)
		conf.Resultado, conf.Erro = mensagens.ComandoFalhado, err.Error()
		return a.confirmar(ctx, conf)
	}
	a.enviados.Inc()
	a.latencia.Observar(latencia)
	conf.Resultado, conf.EstadoLido = mensagens.ComandoConfirmado, &lido
	a.mu.Lock()
	a.aplicada[cmd.AtuadorID] = conf
	a.mu.Unlock()
	a.log.Info("painel atualizado", "atuador", cmd.AtuadorID, "estado", lido, "texto", cmd.Texto, "versao", cmd.Versao,
		"latencia_ms", conf.LatenciaMs)
	return a.confirmar(ctx, conf)
}

func (a *Atuacao) confirmar(ctx context.Context, c mensagens.ConfirmacaoAtuacao) error {
	_, err := a.pub.Publicar(ctx, mensagens.TopicoConfirmacoesAtuacao, c.AtuadorID, mensagens.TipoConfirmacaoAtuacao, c)
	return err
}
