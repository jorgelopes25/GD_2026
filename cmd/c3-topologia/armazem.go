package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// Armazem é o que o C3 precisa da base de dados, através do C9. A implementação real é armazemC9; os testes
// usam uma falsa em memória.
type Armazem interface {
	Listar(ctx context.Context) (acessobd.TopologiaCompleta, error)
	EstaVazia(ctx context.Context) (bool, error)
	// Gravar cria (versão esperada 0) ou edita um elemento. Devolve o elemento gravado, com a nova versão.
	Gravar(ctx context.Context, tipo mensagens.TipoElemento, elemento any, versaoEsperada int) (json.RawMessage, error)
	Remover(ctx context.Context, tipo mensagens.TipoElemento, id string, versaoEsperada int) error
	AtribuicoesAtivas(ctx context.Context, espacoID string) (int, error)
	// OcupadosParque devolve as viaturas ocupadas agora (0 se o parque ainda não tem estado).
	OcupadosParque(ctx context.Context, parqueID string) (int, error)
}

// operacoesGravar liga o tipo de elemento à operação do C9.
var operacoesGravar = map[mensagens.TipoElemento]string{
	mensagens.ElementoParque:  "topologia.gravar_parque",
	mensagens.ElementoEspaco:  "topologia.gravar_espaco",
	mensagens.ElementoFonte:   "topologia.gravar_fonte",
	mensagens.ElementoAtuador: "topologia.gravar_atuador",
}

// armazemC9 usa o cliente de acesso a dados.
type armazemC9 struct {
	cli *acessobd.Cliente
}

func (a *armazemC9) Listar(ctx context.Context) (acessobd.TopologiaCompleta, error) {
	var tc acessobd.TopologiaCompleta
	err := a.cli.Executar(ctx, "topologia.listar", "topologia", map[string]any{}, &tc)
	return tc, err
}

func (a *armazemC9) EstaVazia(ctx context.Context) (bool, error) {
	var r acessobd.VaziaResultado
	err := a.cli.Executar(ctx, "topologia.esta_vazia", "topologia", map[string]any{}, &r)
	return r.Vazia, err
}

func (a *armazemC9) Gravar(ctx context.Context, tipo mensagens.TipoElemento, elemento any, versaoEsperada int) (json.RawMessage, error) {
	op, ok := operacoesGravar[tipo]
	if !ok {
		return nil, fmt.Errorf("tipo %s não se grava", tipo)
	}
	bruto, err := json.Marshal(elemento)
	if err != nil {
		return nil, err
	}
	var r json.RawMessage
	err = a.cli.Executar(ctx, op, idDoElemento(elemento), acessobd.GravarParams{Elemento: bruto, VersaoEsperada: versaoEsperada}, &r)
	return r, err
}

func (a *armazemC9) Remover(ctx context.Context, tipo mensagens.TipoElemento, id string, versaoEsperada int) error {
	return a.cli.Executar(ctx, "topologia.remover_elemento", id,
		acessobd.RemoverParams{Tipo: tipo, ID: id, VersaoEsperada: versaoEsperada}, nil)
}

func (a *armazemC9) AtribuicoesAtivas(ctx context.Context, espacoID string) (int, error) {
	var r acessobd.ContagemResultado
	err := a.cli.Executar(ctx, "topologia.atribuicoes_ativas_no_espaco", espacoID, acessobd.IdParams{EspacoID: espacoID}, &r)
	return int(r.N), err
}

func (a *armazemC9) OcupadosParque(ctx context.Context, parqueID string) (int, error) {
	var p mensagens.EstadoParqueMsg
	err := a.cli.Executar(ctx, "estado.obter_parque", parqueID, acessobd.ParqueParams{ParqueID: parqueID}, &p)
	if err != nil {
		if errors.Is(err, acessobd.ErrNaoEncontrado) {
			return 0, nil
		}
		return 0, err
	}
	return p.Ocupados, nil
}

// idDoElemento lê o identificador de um elemento (espaco_id, fonte_id, atuador_id ou parque_id) para a chave.
func idDoElemento(elemento any) string {
	b, _ := json.Marshal(elemento)
	var campos map[string]json.RawMessage
	json.Unmarshal(b, &campos)
	for _, campo := range []string{"espaco_id", "fonte_id", "atuador_id", "parque_id"} {
		var id string
		if json.Unmarshal(campos[campo], &id) == nil && id != "" {
			return id
		}
	}
	return ""
}
