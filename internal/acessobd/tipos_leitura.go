package acessobd

import (
	"encoding/json"
	"time"
)

// Projecao é uma linha de leitura.projecao: o que o C0 mostra ao Gestor. Remover=true apaga a linha.
type Projecao struct {
	Tipo         string          `json:"tipo"`
	Chave        string          `json:"chave"`
	Dados        json.RawMessage `json:"dados"`
	Remover      bool            `json:"remover"`
	AtualizadoEm time.Time       `json:"atualizado_em"`
}

// PosicaoTopico é a última posição processada de uma partição de um tópico.
type PosicaoTopico struct {
	Topico   string `json:"topico"`
	Particao int32  `json:"particao"`
	Posicao  int64  `json:"posicao"`
}

// AplicarProjecoesParams aplica um lote de projeções e avança as posições, numa só transação.
type AplicarProjecoesParams struct {
	Projecoes []Projecao      `json:"projecoes"`
	Posicoes  []PosicaoTopico `json:"posicoes"`
}

// CarregarParams pede as projeções de certos tipos e todas as posições.
type CarregarParams struct {
	Tipos []string `json:"tipos"`
}

// CarregarResultado é a resposta de leitura.carregar.
type CarregarResultado struct {
	Projecoes []Projecao      `json:"projecoes"`
	Posicoes  []PosicaoTopico `json:"posicoes"`
}

// Utilizador é uma linha de leitura.utilizador, com o hash da palavra-passe (nunca sai do C0).
type Utilizador struct {
	Utilizador       string    `json:"utilizador"`
	HashPalavraPasse string    `json:"hash_palavra_passe"`
	Papel            string    `json:"papel"`
	Ativo            bool      `json:"ativo"`
	CriadoEm         time.Time `json:"criado_em"`
}

// UtilizadorParams identifica um utilizador.
type UtilizadorParams struct {
	Utilizador string `json:"utilizador"`
}

// CriarUtilizadorParams cria um utilizador. papel: GESTOR ou CONSULTA.
type CriarUtilizadorParams struct {
	Utilizador string `json:"utilizador"`
	Hash       string `json:"hash"`
	Papel      string `json:"papel"`
}

// CriarSessaoParams cria uma sessão. O token nunca vai à base de dados: só o seu hash.
type CriarSessaoParams struct {
	TokenHash  string    `json:"token_hash"`
	Utilizador string    `json:"utilizador"`
	ExpiraEm   time.Time `json:"expira_em"`
}

// Sessao é uma linha de leitura.sessao.
type Sessao struct {
	TokenHash      string    `json:"token_hash"`
	Utilizador     string    `json:"utilizador"`
	CriadaEm       time.Time `json:"criada_em"`
	UltimoAcessoEm time.Time `json:"ultimo_acesso_em"`
	ExpiraEm       time.Time `json:"expira_em"`
	Terminada      bool      `json:"terminada"`
}

// TocarSessaoParams renova uma sessão ativa.
type TocarSessaoParams struct {
	TokenHash     string    `json:"token_hash"`
	Agora         time.Time `json:"agora"`
	NovaExpiracao time.Time `json:"nova_expiracao"`
}

// TokenParams identifica uma sessão pelo hash do token.
type TokenParams struct {
	TokenHash string `json:"token_hash"`
}

// RegistarAuditoriaParams regista um comando do Gestor antes de ser executado.
type RegistarAuditoriaParams struct {
	CorrelacaoID string          `json:"correlacao_id"`
	Utilizador   string          `json:"utilizador"`
	Comando      string          `json:"comando"`
	Parametros   json.RawMessage `json:"parametros"`
}

// AuditoriaResultado devolve o identificador do registo de auditoria.
type AuditoriaResultado struct {
	AuditoriaID int64 `json:"auditoria_id"`
}

// ConcluirAuditoriaParams fecha o registo de auditoria com o resultado do comando.
type ConcluirAuditoriaParams struct {
	CorrelacaoID string `json:"correlacao_id"`
	Sucesso      bool   `json:"sucesso"`
	Erro         string `json:"erro"`
}
