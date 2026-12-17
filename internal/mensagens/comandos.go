package mensagens

import "encoding/json"

// ComandoGestor é um comando enviado pelo C0 em nome do Gestor (tópico comandos-gestor, chave correlacao_id).
// O prefixo de comando decide o destinatário: topologia.* → C3, alocacao.* → C4, indicadores.*, regras.*,
// alertas.*, exportacao.* → C6, simulacao.* → C7.
type ComandoGestor struct {
	Comando    string          `json:"comando"`
	Utilizador string          `json:"utilizador"`
	Parametros json.RawMessage `json:"parametros"`
}

// Validar verifica o comando, o utilizador e que os parâmetros são JSON válido, se existirem.
func (c ComandoGestor) Validar() error {
	if err := exigirTexto("comando", c.Comando); err != nil {
		return err
	}
	if err := exigirTexto("utilizador", c.Utilizador); err != nil {
		return err
	}
	if len(c.Parametros) > 0 && !json.Valid(c.Parametros) {
		return valorInvalido("parametros")
	}
	return nil
}

// RespostaGestor é a resposta de um serviço ao comando do Gestor (tópico respostas-gestor).
type RespostaGestor struct {
	Sucesso bool            `json:"sucesso"`
	Codigo  CodigoResposta  `json:"codigo"`
	Erro    string          `json:"erro"`
	Dados   json.RawMessage `json:"dados"`
}

// Validar verifica o código. Para o Gestor, DUPLICADO não é um código válido (só existe no acesso a dados).
func (r RespostaGestor) Validar() error {
	if err := exigirEnum("codigo", r.Codigo); err != nil {
		return err
	}
	if r.Codigo == CodigoDuplicado {
		return valorInvalido("codigo")
	}
	if len(r.Dados) > 0 && !json.Valid(r.Dados) {
		return valorInvalido("dados")
	}
	return nil
}

// PedidoBD é um pedido ao C9 Acesso a Dados (tópico pedidos-bd). correlacao_id do envelope é igual a pedido_id.
type PedidoBD struct {
	PedidoID       string          `json:"pedido_id"`
	Operacao       string          `json:"operacao"`
	ChaveOrdenacao string          `json:"chave_ordenacao"`
	Parametros     json.RawMessage `json:"parametros"`
}

// Validar verifica o identificador, a operação, a chave de ordenação e os parâmetros.
func (p PedidoBD) Validar() error {
	if err := exigirTexto("pedido_id", p.PedidoID); err != nil {
		return err
	}
	if err := exigirTexto("operacao", p.Operacao); err != nil {
		return err
	}
	if err := exigirTexto("chave_ordenacao", p.ChaveOrdenacao); err != nil {
		return err
	}
	if len(p.Parametros) > 0 && !json.Valid(p.Parametros) {
		return valorInvalido("parametros")
	}
	return nil
}

// RespostaBD é a resposta do C9 a um pedido (tópico respostas-bd, chave <origem>/<instancia>).
type RespostaBD struct {
	PedidoID string          `json:"pedido_id"`
	Sucesso  bool            `json:"sucesso"`
	Codigo   CodigoResposta  `json:"codigo"`
	Erro     string          `json:"erro"`
	Dados    json.RawMessage `json:"dados"`
}

// Validar verifica o identificador do pedido e o código (inclui DUPLICADO).
func (r RespostaBD) Validar() error {
	if err := exigirTexto("pedido_id", r.PedidoID); err != nil {
		return err
	}
	if err := exigirEnum("codigo", r.Codigo); err != nil {
		return err
	}
	if len(r.Dados) > 0 && !json.Valid(r.Dados) {
		return valorInvalido("dados")
	}
	return nil
}
