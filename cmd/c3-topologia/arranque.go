package main

import (
	"context"
	"log/slog"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/topologia"
)

// arrancar carrega a topologia e publica-a. Se a base de dados estiver vazia, grava primeiro o ficheiro de
// referência (validado). Depois publica tudo em configuracao com as versões da base de dados: republicar a mesma
// versão é inofensivo para os consumidores.
func arrancar(ctx context.Context, arm Armazem, pub Publicador, caminho string, log *slog.Logger) (int, error) {
	vazia, err := arm.EstaVazia(ctx)
	if err != nil {
		return 0, err
	}
	if vazia {
		ref, err := dadosref.LerTopologia(caminho)
		if err != nil {
			return 0, err
		}
		if err := topologia.ValidarTopologia(ref); err != nil {
			return 0, err
		}
		if err := gravarReferencia(ctx, arm, ref); err != nil {
			return 0, err
		}
		log.Info("topologia de referência gravada", "ficheiro", caminho)
	}

	tc, err := arm.Listar(ctx)
	if err != nil {
		return 0, err
	}
	return publicarTudo(ctx, pub, tc)
}

// gravarReferencia grava o parque, os espaços, as fontes e os atuadores, por esta ordem (as referências exigem-no).
// As vias não têm operação no C9 nesta fase: se o ficheiro as tiver, avisa-se em vez de as ignorar em silêncio.
func gravarReferencia(ctx context.Context, arm Armazem, ref dadosref.Topologia) error {
	if _, err := arm.Gravar(ctx, mensagens.ElementoParque, parqueDaBase(ref.Parque), 0); err != nil {
		return err
	}
	for _, e := range ref.Espacos {
		if _, err := arm.Gravar(ctx, mensagens.ElementoEspaco, espacoDaBase(e), 0); err != nil {
			return err
		}
	}
	for _, f := range ref.Fontes {
		if _, err := arm.Gravar(ctx, mensagens.ElementoFonte, fonteDaBase(f), 0); err != nil {
			return err
		}
	}
	for _, a := range ref.Atuadores {
		if _, err := arm.Gravar(ctx, mensagens.ElementoAtuador, atuadorDaBase(a), 0); err != nil {
			return err
		}
	}
	return nil
}
