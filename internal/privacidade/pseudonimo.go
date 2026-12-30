// Package privacidade trata os identificadores de viatura (RNF05): substitui-os por um pseudónimo na origem (C1) e
// retira-os do conteúdo original das anomalias. O tópico eventos-validados tem retenção infinita, por isso apagar
// depois não chega: o valor em claro nunca pode lá entrar.
package privacidade

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// TamanhoMinimoSegredo é o mínimo de caracteres de SEGREDO_PSEUDONIMIZACAO.
const TamanhoMinimoSegredo = 32

// Removido fica no lugar do viatura_id no conteúdo original de uma anomalia.
const Removido = "[removido]"

const (
	prefixo   = "P-"
	digitosID = 16
)

var formaPseudonimo = regexp.MustCompile(`^P-[0-9a-f]{16}$`)

// viaturaEmTexto apanha o campo num JSON estragado (truncado, por exemplo), onde não se consegue ler o objeto.
// O valor pode não ter as aspas finais.
var viaturaEmTexto = regexp.MustCompile(`(?i)("viatura_id"\s*:\s*)("(?:[^"\\]|\\.)*(?:"|\\?$)|[^",}\]\s][^,}\]\s]*)`)

// ValidarSegredo recusa um segredo curto: com poucos caracteres, descobre-se por tentativas.
func ValidarSegredo(segredo string) error {
	if len(segredo) < TamanhoMinimoSegredo {
		return fmt.Errorf("SEGREDO_PSEUDONIMIZACAO tem de ter pelo menos %d caracteres", TamanhoMinimoSegredo)
	}
	return nil
}

// Pseudonimo devolve "P-" e os primeiros 16 caracteres hexadecimais de HMAC-SHA256(segredo, valor). É determinista:
// a mesma viatura tem sempre o mesmo pseudónimo, enquanto o segredo não mudar.
func Pseudonimo(segredo []byte, valor string) string {
	h := hmac.New(sha256.New, segredo)
	h.Write([]byte(valor))
	return prefixo + hex.EncodeToString(h.Sum(nil))[:digitosID]
}

// Pseudonimizar aplica Pseudonimo a um campo opcional. Nulo e vazio ficam nulos: não identificam ninguém.
func Pseudonimizar(segredo []byte, valor *string) *string {
	if valor == nil || *valor == "" {
		return nil
	}
	p := Pseudonimo(segredo, *valor)
	return &p
}

// EPseudonimo diz se o texto tem a forma de um pseudónimo. Serve de guarda à saída (exportação).
func EPseudonimo(s string) bool { return formaPseudonimo.MatchString(s) }

// LimparPayload devolve o conteúdo original de uma anomalia sem o valor de viatura_id. Um payload que não é um
// objeto JSON vem como string JSON (com o texto recebido, talvez truncado): aí a procura é no texto.
func LimparPayload(payload json.RawMessage) json.RawMessage {
	if len(payload) == 0 {
		return payload
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber() // os números ficam como vieram
	var v any
	if err := dec.Decode(&v); err != nil {
		b, _ := json.Marshal(limparTexto(string(payload)))
		return b
	}
	limpo, mudou := limparValor(v)
	if !mudou {
		return payload
	}
	b, err := json.Marshal(limpo)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return b
}

func limparTexto(s string) string {
	return viaturaEmTexto.ReplaceAllStringFunc(s, func(par string) string {
		m := viaturaEmTexto.FindStringSubmatch(par)
		if m[2] == "null" {
			return par
		}
		return m[1] + `"` + Removido + `"`
	})
}

func limparValor(v any) (any, bool) {
	mudou := false
	switch x := v.(type) {
	case string:
		s := limparTexto(x)
		return s, s != x
	case map[string]any:
		for k, valor := range x {
			// EqualFold: o Go lê "VIATURA_ID" como viatura_id.
			if strings.EqualFold(k, "viatura_id") {
				if valor != nil {
					x[k], mudou = Removido, true
				}
				continue
			}
			if novo, m := limparValor(valor); m {
				x[k], mudou = novo, true
			}
		}
	case []any:
		for i := range x {
			if novo, m := limparValor(x[i]); m {
				x[i], mudou = novo, true
			}
		}
	}
	return v, mudou
}
