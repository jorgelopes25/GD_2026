package mensagens

import "testing"

func TestChavesDeParticao(t *testing.T) {
	casos := []struct{ obtido, esperado string }{
		{ChaveConfiguracao("ESPACO", "CAIS03"), "ESPACO:CAIS03"},
		{ChaveParque("CCTB"), "PARQUE:CCTB"},
		{ChaveResposta("c0-gateway", "abc"), "c0-gateway/abc"},
		{ChaveIndicador("taxa_ocupacao", "CAIS03"), "taxa_ocupacao|CAIS03"},
	}
	for _, c := range casos {
		if c.obtido != c.esperado {
			t.Errorf("chave = %q, esperado %q", c.obtido, c.esperado)
		}
	}
}

func TestTopicosSaoDezasseisSemRepeticoes(t *testing.T) {
	topicos := Topicos()
	if len(topicos) != 16 {
		t.Fatalf("Topicos() tem %d tópicos, esperado 16", len(topicos))
	}
	vistos := map[string]bool{}
	for _, tp := range topicos {
		if vistos[tp] {
			t.Errorf("tópico repetido: %s", tp)
		}
		vistos[tp] = true
	}
	for _, esperado := range []string{"eventos-validados", "comandos-atuacao", "simulacao-resultados"} {
		if !vistos[esperado] {
			t.Errorf("falta o tópico %s", esperado)
		}
	}
}
