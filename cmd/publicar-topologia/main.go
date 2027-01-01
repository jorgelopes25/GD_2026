// publicar-topologia lê dados/topologia_referencia.json e publica cada elemento no tópico configuracao.
//
// ATENÇÃO: é só para desenvolvimento, antes de o C3 Topologia existir. Em operação quem publica a configuração
// é o C3, e este utilitário não deve ser usado nessa altura.
//
//	go run ./cmd/publicar-topologia
//	FICHEIRO_TOPOLOGIA=dados/topologia_referencia.json KAFKA_BROKERS=localhost:9094 go run ./cmd/publicar-topologia
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/config"
	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/registo"
)

// versaoInicial é a versão com que se publica cada elemento. Republicar com a mesma versão é ignorado pelos consumidores.
const versaoInicial = 1

func main() {
	config.CarregarEnv(".env")
	log := registo.Novo("publicar-topologia", "desenvolvimento", "info")
	if err := correr(log); err != nil {
		log.Error("publicação falhou", "erro", err)
		os.Exit(1)
	}
}

func correr(log *slog.Logger) error {
	caminho := config.Texto("FICHEIRO_TOPOLOGIA", "dados/topologia_referencia.json")
	topo, err := dadosref.LerTopologia(caminho)
	if err != nil {
		return err
	}

	kcfg := kafka.Config{
		Brokers:    config.Lista("KAFKA_BROKERS", []string{"localhost:9094"}),
		Origem:     "publicar-topologia",
		Utilizador: kafka.UtilizadorAdmin,
		Instancia:  "desenvolvimento",
		Log:        log,
	}
	prod, err := kafka.NovoProdutor(kcfg)
	if err != nil {
		return err
	}
	defer prod.Fechar()

	ctx, cancelar := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelar()
	if err := prod.Ligar(ctx); err != nil {
		return err
	}

	elementos, err := elementosDaTopologia(topo)
	if err != nil {
		return err
	}
	for _, e := range elementos {
		if _, err := prod.Publicar(ctx, mensagens.TopicoConfiguracao, mensagens.ChaveConfiguracao(string(e.Tipo), e.ID),
			mensagens.TipoElementoConfiguracao, e); err != nil {
			return fmt.Errorf("publicar %s:%s: %w", e.Tipo, e.ID, err)
		}
	}
	log.Info("topologia publicada", "ficheiro", caminho, "elementos", len(elementos))
	return nil
}

// elementosDaTopologia converte a topologia em elementos de configuração, um por parque, espaço, fonte e atuador.
func elementosDaTopologia(t dadosref.Topologia) ([]mensagens.ElementoConfiguracao, error) {
	var out []mensagens.ElementoConfiguracao
	add := func(tipo mensagens.TipoElemento, id string, dados any) error {
		b, err := json.Marshal(dados)
		if err != nil {
			return fmt.Errorf("serializar %s:%s: %w", tipo, id, err)
		}
		out = append(out, mensagens.ElementoConfiguracao{Tipo: tipo, ID: id, Versao: versaoInicial, Dados: b})
		return nil
	}
	if err := add(mensagens.ElementoParque, t.Parque.ParqueID, t.Parque); err != nil {
		return nil, err
	}
	for _, e := range t.Espacos {
		if err := add(mensagens.ElementoEspaco, e.EspacoID, e); err != nil {
			return nil, err
		}
	}
	for _, f := range t.Fontes {
		if err := add(mensagens.ElementoFonte, f.FonteID, f); err != nil {
			return nil, err
		}
	}
	for _, a := range t.Atuadores {
		if err := add(mensagens.ElementoAtuador, a.AtuadorID, a); err != nil {
			return nil, err
		}
	}
	return out, nil
}
