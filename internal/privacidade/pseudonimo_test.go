package privacidade

import (
	"encoding/json"
	"strings"
	"testing"
)

var segredo = []byte("um-segredo-de-teste-com-32-caracteres!")

func TestPseudonimoDeterministaEDependenteDoSegredo(t *testing.T) {
	a := Pseudonimo(segredo, "V-0042")
	if a != Pseudonimo(segredo, "V-0042") {
		t.Fatal("a mesma viatura devia ter sempre o mesmo pseudónimo")
	}
	if !EPseudonimo(a) || strings.Contains(a, "0042") {
		t.Fatalf("pseudónimo com forma inesperada: %q", a)
	}
	if a == Pseudonimo([]byte("outro-segredo-de-teste-com-32-caracteres"), "V-0042") {
		t.Fatal("segredos diferentes deviam dar pseudónimos diferentes")
	}
	if a == Pseudonimo(segredo, "V-0043") {
		t.Fatal("viaturas diferentes deviam ter pseudónimos diferentes")
	}
}

// Valor de referência calculado fora do Go: printf '%s' V-0042 | openssl dgst -sha256 -hmac <segredo>.
func TestPseudonimoValorDeReferencia(t *testing.T) {
	if got := Pseudonimo(segredo, "V-0042"); got != "P-05379ca92a288810" {
		t.Fatalf("Pseudonimo = %s", got)
	}
}

func TestPseudonimizarNuloEVazio(t *testing.T) {
	vazio := ""
	if Pseudonimizar(segredo, nil) != nil || Pseudonimizar(segredo, &vazio) != nil {
		t.Fatal("nulo e vazio deviam ficar nulos")
	}
}

func TestValidarSegredo(t *testing.T) {
	if ValidarSegredo(strings.Repeat("a", 31)) == nil {
		t.Fatal("31 caracteres deviam ser recusados")
	}
	if err := ValidarSegredo(strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
}

func TestLimparPayload(t *testing.T) {
	comoTexto := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	casos := map[string]string{
		"objeto":            `{"evento_id":"E1","viatura_id":"V-0042","n":12345678901234567890}`,
		"maiúsculas":        `{"VIATURA_ID":"V-0042"}`,
		"dentro de lista":   `[{"a":{"viatura_id":"V-0042"}}]`,
		"número":            `{"viatura_id":42}`,
		"texto truncado":    comoTexto(`{"evento_id":"E1","viatura_id":"V-0042","tipo_ev`),
		"valor truncado":    comoTexto(`{"evento_id":"E1","viatura_id":"V-004`),
		"escape truncado":   comoTexto(`{"viatura_id":"V-0042\`),
		"número em texto":   comoTexto(`{"viatura_id": 42, "x`),
		"aspas no valor":    comoTexto(`{"viatura_id":"V-\"0042","x`),
		"não é JSON válido": `{"viatura_id":"V-0042"`,
	}
	for nome, entrada := range casos {
		saida := LimparPayload(json.RawMessage(entrada))
		if !json.Valid(saida) {
			t.Errorf("%s: saída não é JSON: %s", nome, saida)
		}
		if strings.Contains(string(saida), "V-") || strings.Contains(string(saida), "42,") || !strings.Contains(string(saida), Removido) {
			t.Errorf("%s: ficou o identificador: %s", nome, saida)
		}
	}
	if s := string(LimparPayload(json.RawMessage(casos["objeto"]))); !strings.Contains(s, "12345678901234567890") || !strings.Contains(s, "E1") {
		t.Errorf("os outros campos deviam ficar iguais: %s", s)
	}
	for _, igual := range []string{``, `null`, `{}`, `{"viatura_id":null,"b":1}`, `"{\"viatura_id\":null,\"x"`, `"S001"`} {
		if s := string(LimparPayload(json.RawMessage(igual))); s != igual {
			t.Errorf("%s mudou para %s sem ter identificador", igual, s)
		}
	}
}
