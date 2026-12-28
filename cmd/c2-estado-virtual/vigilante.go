package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
)

// LimiarFonte: sem eventos durante Desatualizado, a fonte fica DESATUALIZADO; durante Indisponivel, INDISPONIVEL.
type LimiarFonte struct {
	Desatualizado time.Duration
	Indisponivel  time.Duration
}

// LerLimiares lê LIMIARES_SYNC: "TIPO=desatualizado/indisponivel" separados por vírgula, por exemplo
// "SENSOR_VAGA=90s/300s,GPS=120s/600s". Tipos sem entrada (como CANCELA, que só envia quando passa uma viatura)
// não são vigiados. Um valor mal escrito é um erro: o C2 não arranca com vigilância diferente da pedida.
func LerLimiares(texto string) (map[mensagens.TipoFonte]LimiarFonte, error) {
	limiares := map[mensagens.TipoFonte]LimiarFonte{}
	for _, item := range strings.Split(texto, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		tipoTexto, tempos, ok := strings.Cut(item, "=")
		if !ok {
			return nil, fmt.Errorf("LIMIARES_SYNC: %q não tem a forma TIPO=desatualizado/indisponivel", item)
		}
		tipo := mensagens.TipoFonte(strings.TrimSpace(tipoTexto))
		if !tipo.Valido() {
			return nil, fmt.Errorf("LIMIARES_SYNC: tipo de fonte desconhecido %q", tipo)
		}
		desatTexto, indispTexto, ok := strings.Cut(tempos, "/")
		if !ok {
			return nil, fmt.Errorf("LIMIARES_SYNC: %q não tem a forma desatualizado/indisponivel", tempos)
		}
		desat, err := time.ParseDuration(strings.TrimSpace(desatTexto))
		if err != nil {
			return nil, fmt.Errorf("LIMIARES_SYNC %s: %w", tipo, err)
		}
		indisp, err := time.ParseDuration(strings.TrimSpace(indispTexto))
		if err != nil {
			return nil, fmt.Errorf("LIMIARES_SYNC %s: %w", tipo, err)
		}
		if desat <= 0 || indisp <= desat {
			return nil, fmt.Errorf("LIMIARES_SYNC %s: é preciso 0 < desatualizado (%s) < indisponivel (%s)", tipo, desat, indisp)
		}
		if _, repetido := limiares[tipo]; repetido {
			return nil, fmt.Errorf("LIMIARES_SYNC: tipo %s repetido", tipo)
		}
		limiares[tipo] = LimiarFonte{Desatualizado: desat, Indisponivel: indisp}
	}
	return limiares, nil
}

// Classificar diz o estado de sincronização de uma fonte cujo último evento foi em `ultimo`.
func Classificar(agora, ultimo time.Time, desat, indisp time.Duration) mensagens.SyncStatus {
	decorrido := agora.Sub(ultimo)
	if decorrido >= indisp {
		return mensagens.SincIndisponivel
	}
	if decorrido >= desat {
		return mensagens.SincDesatualizado
	}
	return mensagens.SincSincronizado
}

// Vigilante marca as fontes caladas como DESATUALIZADO e depois INDISPONIVEL (Tabela 4.5, "fonte indisponível"):
// o espaço mantém o último estado válido, só o sync_status muda. Quando um evento volta a chegar, é o aplicador
// que repõe SINCRONIZADO; o vigilante só agrava.
type Vigilante struct {
	a       *Aplicador
	periodo time.Duration
	log     *slog.Logger

	mudancas      *metricas.Contador
	indisponiveis *metricas.Contador
}

// NovoVigilante liga o vigilante ao aplicador. Tem de ser criado antes de Arrancar ou Reconstruir, para as fontes
// vigiadas sem registo receberem o prazo completo logo no arranque.
func NovoVigilante(a *Aplicador, limiares map[mensagens.TipoFonte]LimiarFonte, periodo time.Duration, reg *metricas.Registo) *Vigilante {
	a.limiares = limiares
	return &Vigilante{
		a: a, periodo: periodo, log: a.log.With("parte", "vigilante"),
		mudancas:      reg.Contador("mudancas_sincronizacao"),
		indisponiveis: reg.Contador("fontes_indisponiveis"),
	}
}

// Executar verifica as fontes a cada período, até o contexto terminar. Uma falha numa volta fica no log e a
// fonte volta a ser vista na seguinte.
func (v *Vigilante) Executar(ctx context.Context) error {
	if len(v.a.limiares) == 0 {
		v.log.Warn("LIMIARES_SYNC vazio: nenhuma fonte é vigiada")
		<-ctx.Done()
		return ctx.Err()
	}
	v.log.Info("vigilante de sincronização a correr", "periodo", v.periodo.String())
	ticker := v.a.rel.NovoTicker(v.periodo)
	defer ticker.Parar()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
			if err := v.Verificar(ctx); err != nil && !errors.Is(err, context.Canceled) {
				v.log.Warn("volta de vigilância incompleta", "erro", err)
			}
		}
	}
}

// Verificar faz uma volta: classifica cada fonte vigiada e, se piorou, grava no C9, publica o espaço com o mesmo
// estado e o novo sync_status e, na passagem a INDISPONIVEL, uma anomalia FONTE_INDISPONIVEL (uma por episódio).
func (v *Vigilante) Verificar(ctx context.Context) error {
	a := v.a
	a.mu.Lock()
	defer a.mu.Unlock()

	agora := a.rel.Agora()
	a.mem.semear(a.fontesVigiadas(), agora) // fontes acrescentadas à topologia depois do arranque
	var primeiroErro error
	for _, s := range a.mem.sincronizacoes() {
		f, ok := a.top.Fonte(s.fonteID)
		if !ok || !f.Ativa {
			continue
		}
		limiar, vigiada := a.limiares[f.TipoFonte]
		if !vigiada {
			continue
		}
		novo := Classificar(agora, s.ultimo, limiar.Desatualizado, limiar.Indisponivel)
		if gravidade(novo) <= gravidade(s.status) {
			continue
		}
		if err := v.mudar(ctx, s, novo, agora, limiar); err != nil && primeiroErro == nil {
			primeiroErro = err
		}
	}
	return primeiroErro
}

func (v *Vigilante) mudar(ctx context.Context, s sincFonte, novo mensagens.SyncStatus, agora time.Time, limiar LimiarFonte) error {
	a := v.a
	// A chave é o espaço, como em registar_transicao: no C9 as duas ficam pela ordem em que chegam.
	if err := a.bd.Executar(ctx, "estado.atualizar_sincronizacao", s.espacoID,
		acessobd.SincronizacaoParams{FonteID: s.fonteID, EspacoID: s.espacoID, SyncStatus: novo}, nil); err != nil {
		return fmt.Errorf("atualizar sincronização de %s em %s: %w", s.fonteID, s.espacoID, err)
	}
	mudouEspaco := a.mem.mudarSync(s.espacoID, s.fonteID, novo)
	v.mudancas.Inc()
	silencio := agora.Sub(s.ultimo).Truncate(time.Second)
	v.log.Info("sincronização da fonte piorou", "fonte_id", s.fonteID, "espaco_id", s.espacoID,
		"de", s.status, "para", novo, "sem_eventos_ha", silencio.String())

	if mudouEspaco {
		if err := a.publicarEspaco(ctx, s.espacoID); err != nil {
			return err
		}
	}
	if novo != mensagens.SincIndisponivel {
		return nil
	}
	v.indisponiveis.Inc()
	if a.semPublicar {
		return nil
	}
	fonteID, espacoID := s.fonteID, s.espacoID
	anom := mensagens.Anomalia{
		AnomaliaID: mensagens.NovoID(agora), Motivo: mensagens.MotivoFonteIndisponivel, Origem: "c2-estado-virtual",
		Detalhe: fmt.Sprintf("sem eventos há %s (limiar de indisponibilidade %s)", silencio, limiar.Indisponivel),
		FonteID: &fonteID, EspacoID: &espacoID, DetetadoEm: agora,
	}
	if _, err := a.pub.Publicar(ctx, mensagens.TopicoAnomalias, fonteID, mensagens.TipoAnomalia, anom); err != nil {
		return fmt.Errorf("publicar anomalia FONTE_INDISPONIVEL de %s: %w", fonteID, err)
	}
	return nil
}
