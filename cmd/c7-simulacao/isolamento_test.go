package main

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const modulo = "github.com/grupo4/pentagono-twinpark/"

// importsInternos junta os pacotes do módulo que uma pasta importa, direta e indiretamente, sem contar os testes.
func importsInternos(t *testing.T, pasta string, vistos map[string]bool) {
	t.Helper()
	ficheiros, err := filepath.Glob(filepath.Join(pasta, "*.go"))
	if err != nil || len(ficheiros) == 0 {
		t.Fatalf("sem ficheiros Go em %s (%v)", pasta, err)
	}
	for _, f := range ficheiros {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		a, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range a.Imports {
			p, dentro := strings.CutPrefix(strings.Trim(imp.Path.Value, `"`), modulo)
			if dentro && !vistos[p] {
				vistos[p] = true
				importsInternos(t, filepath.Join("..", "..", p), vistos)
			}
		}
	}
}

// RNF10: o C7 não tem caminho para a base de dados operacional.
func TestSemAcessoOperacional(t *testing.T) {
	vistos := map[string]bool{}
	importsInternos(t, ".", vistos)
	if vistos["internal/acessobd"] {
		t.Error("o C7 importa internal/acessobd: a simulação não pode aceder à base de dados operacional")
	}
	if !vistos["internal/alocacao"] || !vistos["internal/mensagens"] {
		t.Errorf("a análise dos imports não encontrou os que devia: %v", vistos)
	}
	ficheiros, _ := filepath.Glob("*.go")
	for _, f := range ficheiros {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, proibido := range []string{"C9_DB_PASSWORD", "mysql-operacional", "TopicoPedidosBD", "kafka.ComGrupo"} {
			if strings.Contains(string(b), proibido) {
				t.Errorf("%s menciona %s", f, proibido)
			}
		}
	}
}

type publicadorFalso struct {
	topicos  []string
	payloads []any
	err      error
}

func (p *publicadorFalso) Publicar(_ context.Context, topico, _, _ string, payload any, _ ...kafka.OpcaoPublicar) (mensagens.Envelope, error) {
	p.topicos, p.payloads = append(p.topicos, topico), append(p.payloads, payload)
	return mensagens.Envelope{}, p.err
}

func TestProdutorRestritoSoPublicaResultadosERespostas(t *testing.T) {
	falso := &publicadorFalso{}
	p := produtorRestrito{falso}
	permitidos := 0
	for _, topico := range mensagens.Topicos() {
		_, err := p.Publicar(context.Background(), topico, "k", "t", nil)
		if ok := topico == mensagens.TopicoSimulacaoResultados || topico == mensagens.TopicoRespostasGestor; ok != (err == nil) {
			t.Errorf("%s: erro = %v", topico, err)
		} else if ok {
			permitidos++
		}
	}
	if permitidos != 2 || len(falso.topicos) != 2 {
		t.Errorf("chegaram ao broker: %v", falso.topicos)
	}
}
