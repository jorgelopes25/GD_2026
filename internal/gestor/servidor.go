package gestor

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// TratadorComando trata um comando. Devolve sempre uma resposta (os erros de negócio vão dentro dela).
type TratadorComando func(ctx context.Context, cmd mensagens.ComandoGestor) mensagens.RespostaGestor

// Ok devolve uma resposta de sucesso com os dados dados (serializados em JSON).
func Ok(dados any) mensagens.RespostaGestor {
	b, err := json.Marshal(dados)
	if err != nil {
		return Erro(mensagens.CodigoErroInterno, "dados da resposta não serializam")
	}
	return mensagens.RespostaGestor{Sucesso: true, Codigo: mensagens.CodigoOK, Dados: b}
}

// Erro devolve uma resposta de falha com o código e a mensagem.
func Erro(codigo mensagens.CodigoResposta, mensagem string) mensagens.RespostaGestor {
	return mensagens.RespostaGestor{Sucesso: false, Codigo: codigo, Erro: mensagem}
}

// Servir consome os comandos (grupo próprio de cada serviço) e responde aos do prefixo. Os outros são ignorados
// sem resposta. Um comando com o prefixo mas sem tratador é INVALIDO. Um tratador que entra em pânico é
// ERRO_INTERNO (registado no log). Devolve quando ctx termina.
func Servir(ctx context.Context, cfg kafka.Config, grupo, prefixo string, tratadores map[string]TratadorComando) error {
	return ServirPrefixos(ctx, cfg, grupo, []string{prefixo}, tratadores)
}

// ServirPrefixos é o Servir de um serviço que responde a vários prefixos (o C6: indicadores., regras., alertas.).
func ServirPrefixos(ctx context.Context, cfg kafka.Config, grupo string, prefixos []string, tratadores map[string]TratadorComando) error {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	prod, err := kafka.NovoProdutor(cfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()
	cons, err := kafka.NovoConsumidor(cfg, []string{mensagens.TopicoComandosGestor}, kafka.ComGrupo(grupo))
	if err != nil {
		return err
	}
	defer cons.Fechar()

	return cons.Executar(ctx, func(ctx context.Context, m kafka.Mensagem) error {
		var cmd mensagens.ComandoGestor
		if err := mensagens.Desembrulhar(m.Envelope, mensagens.TipoComandoGestor, &cmd); err != nil {
			log.Error("comando mal formado; descartado", "posicao", m.Posicao, "erro", err)
			return kafka.ErrDescartar
		}
		resp, responder := despachar(ctx, prefixos, tratadores, cmd, log)
		if !responder {
			return nil
		}
		if _, err := prod.Publicar(ctx, mensagens.TopicoRespostasGestor,
			mensagens.ChaveResposta(m.Envelope.Origem, m.Envelope.Instancia),
			mensagens.TipoRespostaGestor, resp, kafka.ComCorrelacao(m.Envelope.CorrelacaoID)); err != nil {
			return fmt.Errorf("publicar resposta ao comando %s: %w", cmd.Comando, err)
		}
		return nil
	})
}

// despachar decide a resposta a um comando. responder=false quando o comando não é deste serviço.
// É a parte pura do Servir: sem Kafka, testável diretamente.
func despachar(ctx context.Context, prefixos []string, tratadores map[string]TratadorComando, cmd mensagens.ComandoGestor, log *slog.Logger) (resp mensagens.RespostaGestor, responder bool) {
	nosso := false
	for _, p := range prefixos {
		nosso = nosso || strings.HasPrefix(cmd.Comando, p)
	}
	if !nosso {
		return mensagens.RespostaGestor{}, false
	}
	if err := cmd.Validar(); err != nil {
		return Erro(mensagens.CodigoInvalido, err.Error()), true
	}
	t, ok := tratadores[cmd.Comando]
	if !ok {
		return Erro(mensagens.CodigoInvalido, "comando sem tratador: "+cmd.Comando), true
	}
	return executar(ctx, t, cmd, log), true
}

// executar corre o tratador, transformando um pânico em ERRO_INTERNO.
func executar(ctx context.Context, t TratadorComando, cmd mensagens.ComandoGestor, log *slog.Logger) (resp mensagens.RespostaGestor) {
	defer func() {
		if p := recover(); p != nil {
			log.Error("tratador de comando entrou em pânico", "comando", cmd.Comando, "panico", fmt.Sprint(p))
			resp = Erro(mensagens.CodigoErroInterno, "erro interno")
		}
	}()
	return t(ctx, cmd)
}
