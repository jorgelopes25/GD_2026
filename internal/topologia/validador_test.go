package topologia

import (
	"errors"
	"strings"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/dadosref"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const topologiaRef = "../../dados/topologia_referencia.json"

// base carrega a topologia de referência, que tem de ser válida, e devolve uma cópia para alterar.
func base(t *testing.T) dadosref.Topologia {
	t.Helper()
	orig, err := dadosref.LerTopologia(topologiaRef)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Copiar(orig)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func codigo(err error) mensagens.CodigoResposta {
	var e *ErroTopologia
	if errors.As(err, &e) {
		return e.Codigo
	}
	return ""
}

func TestTopologiaDeReferenciaEValida(t *testing.T) {
	if err := ValidarTopologia(base(t)); err != nil {
		t.Fatalf("a topologia de referência devia ser válida: %v", err)
	}
}

func TestValidarTopologiaUmaLinhaPorRegra(t *testing.T) {
	casos := []struct {
		nome   string
		mudar  func(*dadosref.Topologia)
		codigo mensagens.CodigoResposta
	}{
		{"ID de espaço em minúsculas", func(d *dadosref.Topologia) { d.Espacos[0].EspacoID = "cais01" }, mensagens.CodigoInvalido},
		{"ID de espaço com mais de 64 caracteres", func(d *dadosref.Topologia) {
			d.Espacos[0].EspacoID = "C" + repetir('A', 64)
		}, mensagens.CodigoInvalido},
		{"ID de espaço com espaço", func(d *dadosref.Topologia) { d.Espacos[0].EspacoID = "CAIS 01" }, mensagens.CodigoInvalido},
		{"ID de parque inválido", func(d *dadosref.Topologia) { d.Parque.ParqueID = "cctb_1" }, mensagens.CodigoInvalido},
		{"enum de tipo de espaço inválido", func(d *dadosref.Topologia) { d.Espacos[0].Tipo = "PRACA" }, mensagens.CodigoInvalido},
		{"capacidade zero", func(d *dadosref.Topologia) { d.Espacos[0].Capacidade = 0 }, mensagens.CodigoInvalido},
		{"comprimento máximo não positivo", func(d *dadosref.Topologia) {
			z := 0.0
			d.Espacos[0].ComprimentoMaxM = &z
		}, mensagens.CodigoInvalido},
		{"cais sem tipos de viatura", func(d *dadosref.Topologia) { d.Espacos[0].TiposViatura = nil }, mensagens.CodigoInvalido},
		{"fonte aponta para espaço inexistente", func(d *dadosref.Topologia) { d.Fontes[0].EspacoID = "NAO-EXISTE" }, mensagens.CodigoInvalido},
		{"atuador aponta para espaço inexistente", func(d *dadosref.Topologia) { d.Atuadores[0].EspacoID = "NAO-EXISTE" }, mensagens.CodigoInvalido},
		{"sensor de vaga num acesso", func(d *dadosref.Topologia) {
			for i := range d.Fontes {
				if d.Fontes[i].TipoFonte == mensagens.FonteSensorVaga {
					d.Fontes[i].EspacoID = "ACESSO-N"
					return
				}
			}
		}, mensagens.CodigoInvalido},
		{"cancela num cais", func(d *dadosref.Topologia) {
			for i := range d.Fontes {
				if d.Fontes[i].TipoFonte == mensagens.FonteCancela {
					d.Fontes[i].EspacoID = "CAIS01"
					return
				}
			}
		}, mensagens.CodigoInvalido},
		{"atuador num lugar", func(d *dadosref.Topologia) {
			for _, e := range d.Espacos {
				if e.Tipo == mensagens.EspacoLugar {
					d.Atuadores[0].EspacoID = e.EspacoID
					return
				}
			}
		}, mensagens.CodigoInvalido},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			d := base(t)
			c.mudar(&d)
			err := ValidarTopologia(d)
			if err == nil {
				t.Fatal("devia ser recusada")
			}
			if got := codigo(err); got != c.codigo {
				t.Fatalf("código = %s (%v); esperado %s", got, err, c.codigo)
			}
		})
	}
}

func repetir(c byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return string(b)
}

func TestRemoverEspacoComFontesOuAtuadoresEConflito(t *testing.T) {
	d := base(t)
	if err := ValidarRemocaoEspaco(d, "CAIS01", 0); codigo(err) != mensagens.CodigoConflito {
		t.Fatalf("remover CAIS01 com sensor/atuador ligados: %v", err)
	}
}

func TestRemoverEspacoComAtribuicoesEConflitoComContagem(t *testing.T) {
	d := base(t)
	// Sem fontes nem atuadores: só interessam as atribuições.
	d.Fontes = nil
	d.Atuadores = nil
	err := ValidarRemocaoEspaco(d, "CAIS04", 2)
	if codigo(err) != mensagens.CodigoConflito {
		t.Fatalf("remover com 2 atribuições ativas: %v", err)
	}
	if err != nil && !strings.Contains(err.Error(), "2 atribuições") {
		t.Fatalf("a mensagem devia dizer quantas: %v", err)
	}
}

func TestRemoverEspacoSemLigacoesEAceite(t *testing.T) {
	d := base(t)
	d.Fontes = nil
	d.Atuadores = nil
	if err := ValidarRemocaoEspaco(d, "CAIS04", 0); err != nil {
		t.Fatalf("remover sem ligações nem atribuições devia ser aceite: %v", err)
	}
}

func TestFecharOuManterEspacoComAtribuicoes(t *testing.T) {
	atual := mensagens.Espaco{EspacoID: "CAIS04", EstadoOperacional: mensagens.OperacionalAtivo}
	fechado := atual
	fechado.EstadoOperacional = mensagens.OperacionalFechado
	if err := ValidarAlteracaoEspaco(atual, fechado, 1); codigo(err) != mensagens.CodigoConflito {
		t.Fatalf("fechar com atribuição ativa: %v", err)
	}
	if err := ValidarAlteracaoEspaco(atual, fechado, 0); err != nil {
		t.Fatalf("fechar sem atribuições devia ser aceite: %v", err)
	}
	if err := ValidarAlteracaoEspaco(atual, atual, 5); err != nil {
		t.Fatalf("manter o estado não é alteração: %v", err)
	}
	manutencao := atual
	manutencao.EstadoOperacional = mensagens.OperacionalManutencao
	if err := ValidarAlteracaoEspaco(atual, manutencao, 1); codigo(err) != mensagens.CodigoConflito {
		t.Fatalf("manutenção com atribuição ativa: %v", err)
	}
}

func TestCapacidadeDoParque(t *testing.T) {
	if err := ValidarCapacidadeParque(10, 12); codigo(err) != mensagens.CodigoConflito {
		t.Fatalf("capacidade 10 com 12 ocupados: %v", err)
	}
	if err := ValidarCapacidadeParque(12, 12); err != nil {
		t.Fatalf("capacidade igual à ocupação é aceite: %v", err)
	}
	if err := ValidarCapacidadeParque(0, 0); codigo(err) != mensagens.CodigoInvalido {
		t.Fatalf("capacidade zero: %v", err)
	}
}
