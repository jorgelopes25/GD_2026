// Package mensagens define os contratos das mensagens Kafka do Pentágono TwinPark.
// Todos os serviços importam este pacote; não se criam structs paralelas noutros pacotes.
package mensagens

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// VersaoEsquemaAtual é a única versão de envelope aceite por Desembrulhar.
const VersaoEsquemaAtual = 1

// Envelope é o invólucro comum de todas as mensagens Kafka (contexto, secção 5).
type Envelope struct {
	MensagemID    string          `json:"mensagem_id"`
	Tipo          string          `json:"tipo"`
	VersaoEsquema int             `json:"versao_esquema"`
	Origem        string          `json:"origem"`
	Instancia     string          `json:"instancia"`
	CorrelacaoID  string          `json:"correlacao_id,omitempty"`
	CriadoEm      time.Time       `json:"criado_em"`
	Payload       json.RawMessage `json:"payload"`
}

// NovoEnvelope serializa o payload, gera MensagemID com NovoID e CriadoEm em UTC, truncado ao milissegundo.
func NovoEnvelope(tipo, origem, instancia string, payload any, agora time.Time) (Envelope, error) {
	bruto, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("serializar payload do tipo %s: %w", tipo, err)
	}
	return Envelope{
		MensagemID:    NovoID(agora),
		Tipo:          tipo,
		VersaoEsquema: VersaoEsquemaAtual,
		Origem:        origem,
		Instancia:     instancia,
		CriadoEm:      agora.UTC().Truncate(time.Millisecond),
		Payload:       bruto,
	}, nil
}

// Desembrulhar valida o tipo e a versão do envelope e faz Unmarshal do payload para destino.
func Desembrulhar(e Envelope, tipoEsperado string, destino any) error {
	if e.Tipo != tipoEsperado {
		return fmt.Errorf("tipo inesperado: esperado %q, recebido %q", tipoEsperado, e.Tipo)
	}
	if e.VersaoEsquema != VersaoEsquemaAtual {
		return fmt.Errorf("versão de esquema não suportada: %d (aceite: %d)", e.VersaoEsquema, VersaoEsquemaAtual)
	}
	if err := json.Unmarshal(e.Payload, destino); err != nil {
		return fmt.Errorf("ler payload do tipo %s: %w", tipoEsperado, err)
	}
	return nil
}

// alfabetoCrockford é o alfabeto base32 de Crockford usado pelo ULID.
const alfabetoCrockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NovoID devolve um ULID de 26 caracteres: 48 bits de milissegundos seguidos de 80 bits de crypto/rand.
// Ordena-se por tempo. Sem dependências externas.
//
// Se crypto/rand falhar (não acontece em sistemas normais), o processo para: um ID sem aleatoriedade
// podia repetir-se e corromper a deduplicação.
func NovoID(agora time.Time) string {
	var aleatorio [10]byte
	if _, err := rand.Read(aleatorio[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand indisponível para gerar identificadores: %v", err))
	}

	ms := uint64(agora.UnixMilli())
	var id [26]byte

	// 10 caracteres para o tempo: 48 bits, codificados de 5 em 5 bits (o último caractere cobre o topo).
	for i := 9; i >= 0; i-- {
		id[i] = alfabetoCrockford[ms&0x1F]
		ms >>= 5
	}

	// 16 caracteres para os 80 bits aleatórios.
	bits := uint64(0)
	nBits := 0
	pos := 10
	for _, b := range aleatorio {
		bits = bits<<8 | uint64(b)
		nBits += 8
		for nBits >= 5 {
			nBits -= 5
			id[pos] = alfabetoCrockford[(bits>>nBits)&0x1F]
			pos++
		}
	}
	return string(id[:])
}

// IDValido diz se s tem a forma de um identificador do NovoID: 26 caracteres do alfabeto Crockford. Usa-se antes de
// pôr um identificador vindo de fora num caminho de ficheiro.
func IDValido(s string) bool {
	if len(s) != 26 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune(alfabetoCrockford, c) {
			return false
		}
	}
	return true
}
