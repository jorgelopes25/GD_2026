package main

import (
	"context"
	"encoding/json"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Publicador é o que o C3 precisa do Kafka para publicar a configuração. O kafka.Produtor cumpre-o.
type Publicador interface {
	Publicar(ctx context.Context, topico, chave, tipo string, payload any, opcoes ...kafka.OpcaoPublicar) (mensagens.Envelope, error)
}

// publicarElemento põe um elemento em configuracao (compactado, chave TIPO:id). Os consumidores só aplicam
// versões mais recentes, por isso a versão é a da base de dados.
func publicarElemento(ctx context.Context, pub Publicador, tipo mensagens.TipoElemento, id string, versao int, dados any) error {
	b, err := json.Marshal(dados)
	if err != nil {
		return err
	}
	elemento := mensagens.ElementoConfiguracao{Tipo: tipo, ID: id, Versao: versao, Dados: b}
	_, err = pub.Publicar(ctx, mensagens.TopicoConfiguracao, mensagens.ChaveConfiguracao(string(tipo), id),
		mensagens.TipoElementoConfiguracao, elemento)
	return err
}

// publicarRemocao põe a remoção em configuracao: mesma chave, removido=true, versão mais alta que a anterior.
func publicarRemocao(ctx context.Context, pub Publicador, tipo mensagens.TipoElemento, id string, versao int) error {
	elemento := mensagens.ElementoConfiguracao{Tipo: tipo, ID: id, Versao: versao, Removido: true}
	_, err := pub.Publicar(ctx, mensagens.TopicoConfiguracao, mensagens.ChaveConfiguracao(string(tipo), id),
		mensagens.TipoElementoConfiguracao, elemento)
	return err
}

// publicarTudo põe todos os elementos da topologia em configuracao, com as versões da base de dados.
func publicarTudo(ctx context.Context, pub Publicador, tc acessobd.TopologiaCompleta) (int, error) {
	n := 0
	if tc.Parque != nil {
		if err := publicarElemento(ctx, pub, mensagens.ElementoParque, tc.Parque.ParqueID, tc.Parque.Versao,
			parqueParaMensagem(*tc.Parque)); err != nil {
			return n, err
		}
		n++
	}
	for _, e := range tc.Espacos {
		if err := publicarElemento(ctx, pub, mensagens.ElementoEspaco, e.EspacoID, e.Versao, espacoParaMensagem(e)); err != nil {
			return n, err
		}
		n++
	}
	for _, f := range tc.Fontes {
		if err := publicarElemento(ctx, pub, mensagens.ElementoFonte, f.FonteID, f.Versao, fonteParaMensagem(f)); err != nil {
			return n, err
		}
		n++
	}
	for _, a := range tc.Atuadores {
		if err := publicarElemento(ctx, pub, mensagens.ElementoAtuador, a.AtuadorID, a.Versao, atuadorParaMensagem(a)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
