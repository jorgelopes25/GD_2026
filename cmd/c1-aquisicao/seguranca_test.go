package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// saidasProibidas são as chamadas que abririam uma ligação de saída para um dispositivo (RNF12).
var saidasProibidas = map[string]map[string]bool{
	"net":  {"Dial": true, "DialUDP": true, "DialTCP": true, "DialIP": true},
	"http": {"Post": true, "PostForm": true, "NewRequest": true, "NewRequestWithContext": true},
}

// TestSemCanaisDeSaida percorre os ficheiros do pacote e falha se algum abre uma ligação de saída.
// O C1 só recebe; quem comanda equipamento é o C8, e só para sinalização.
func TestSemCanaisDeSaida(t *testing.T) {
	ficheiros, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	conjunto := token.NewFileSet()
	analisados := 0
	for _, f := range ficheiros {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fonte, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		arvore, err := parser.ParseFile(conjunto, f, fonte, 0)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		analisados++
		// escalas.go é uma exceção autorizada: consulta o Sistema de Escalas (dados, não comando).
		if f == "escalas.go" {
			continue
		}
		ast.Inspect(arvore, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pacote, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if saidasProibidas[pacote.Name][sel.Sel.Name] {
				t.Errorf("%s: %s.%s abre uma saída; o C1 não pode falar com dispositivos (RNF12)",
					conjunto.Position(sel.Pos()), pacote.Name, sel.Sel.Name)
			}
			return true
		})
	}
	if analisados == 0 {
		t.Fatal("nenhum ficheiro analisado")
	}
}
