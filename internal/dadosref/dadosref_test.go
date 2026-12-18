package dadosref

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Caminhos relativos a internal/dadosref, onde corre go test.
const (
	topologiaReal = "../../dados/topologia_referencia.json"
	escalaReal    = "../../dados/escala_exemplo.csv"
	cenarioReal   = "../../cenarios/demo.json"
)

func escreverTemp(t *testing.T, nome, conteudo string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), nome)
	if err := os.WriteFile(p, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFicheirosReaisCarregamSemErro(t *testing.T) {
	topo, err := LerTopologia(topologiaReal)
	if err != nil {
		t.Fatalf("topologia: %v", err)
	}
	linhas, err := LerEscalaCSV(escalaReal)
	if err != nil {
		t.Fatalf("escala: %v", err)
	}
	if err := ValidarEscala(topo, linhas); err != nil {
		t.Fatalf("escala incompatível com a topologia: %v", err)
	}
	cen, err := LerCenario(cenarioReal)
	if err != nil {
		t.Fatalf("cenário: %v", err)
	}
	if err := ValidarCenario(topo, cen); err != nil {
		t.Fatalf("cenário incompatível com a topologia: %v", err)
	}
}

func TestContagensDaTopologiaDeReferencia(t *testing.T) {
	topo, err := LerTopologia(topologiaReal)
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Espacos) != 54 {
		t.Errorf("espaços = %d; esperado 54", len(topo.Espacos))
	}
	if len(topo.Fontes) != 54 {
		t.Errorf("fontes = %d; esperado 54", len(topo.Fontes))
	}
	if len(topo.Atuadores) != 12 {
		t.Errorf("atuadores = %d; esperado 12", len(topo.Atuadores))
	}
	if topo.Parque.CapacidadeViaturas != 60 {
		t.Errorf("capacidade do parque = %d; esperado 60", topo.Parque.CapacidadeViaturas)
	}
}

func TestLugaresRespeitamOsTiposDaEspecificacao(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	for _, e := range topo.Espacos {
		if !strings.HasPrefix(e.EspacoID, "LUG") {
			continue
		}
		num := e.EspacoID[3:]
		temArticulado := false
		for _, tp := range e.TiposViatura {
			if tp == "ARTICULADO" {
				temArticulado = true
			}
		}
		grande := num >= "031"
		if grande && !temArticulado {
			t.Errorf("%s devia aceitar ARTICULADO", e.EspacoID)
		}
		if !grande && temArticulado {
			t.Errorf("%s não devia aceitar ARTICULADO", e.EspacoID)
		}
		if grande && *e.ComprimentoMaxM != 19.0 {
			t.Errorf("%s tem %v m; esperado 19", e.EspacoID, *e.ComprimentoMaxM)
		}
	}
}

func TestTopologiaComFonteParaEspacoInexistente(t *testing.T) {
	p := escreverTemp(t, "topo.json", `{
	  "parque": {"parque_id": "P", "designacao": "x", "capacidade_viaturas": 1},
	  "espacos": [{"espaco_id": "CAIS01", "tipo": "CAIS", "designacao": "Cais 1", "zona": "N",
	               "capacidade": 1, "tipos_viatura": ["URBANO"], "estado_operacional": "ATIVO"}],
	  "fontes": [{"fonte_id": "SENSOR-X", "tipo_fonte": "SENSOR_VAGA", "espaco_id": "CAIS99", "ativa": true}],
	  "atuadores": [], "vias": []
	}`)
	_, err := LerTopologia(p)
	if err == nil {
		t.Fatal("aceitou uma fonte apontada a um espaço inexistente")
	}
	if !strings.Contains(err.Error(), "SENSOR-X") || !strings.Contains(err.Error(), "CAIS99") {
		t.Errorf("o erro devia dizer o ID da fonte e do espaço: %v", err)
	}
}

func TestTopologiaComIdRepetidoEErro(t *testing.T) {
	p := escreverTemp(t, "topo.json", `{
	  "parque": {"parque_id": "P", "designacao": "x", "capacidade_viaturas": 1},
	  "espacos": [
	    {"espaco_id": "CAIS01", "tipo": "CAIS", "designacao": "a", "zona": "N", "capacidade": 1, "tipos_viatura": ["URBANO"], "estado_operacional": "ATIVO"},
	    {"espaco_id": "CAIS01", "tipo": "CAIS", "designacao": "b", "zona": "N", "capacidade": 1, "tipos_viatura": ["URBANO"], "estado_operacional": "ATIVO"}
	  ], "fontes": [], "atuadores": [], "vias": []
	}`)
	if _, err := LerTopologia(p); err == nil || !strings.Contains(err.Error(), "CAIS01") {
		t.Errorf("erro = %v; esperado ID repetido CAIS01", err)
	}
}

func TestEscalaComPartidaNaoPosteriorDizALinha(t *testing.T) {
	p := escreverTemp(t, "escala.csv", strings.Join([]string{
		"servico_id,viatura_id,tipo_viatura,comprimento_m,espaco_preferido,chegada_offset,partida_offset",
		"S001,,URBANO,12,CAIS01,7h00m,7h10m",
		"S002,,MINI,7,,8h00m,8h00m",
	}, "\n")+"\n")
	_, err := LerEscalaCSV(p)
	if err == nil {
		t.Fatal("aceitou partida igual à chegada")
	}
	if !strings.Contains(err.Error(), "linha 3") || !strings.Contains(err.Error(), "S002") {
		t.Errorf("o erro devia dizer a linha 3 e o serviço S002: %v", err)
	}
}

func TestEscalaComCabecalhoErradoEErro(t *testing.T) {
	p := escreverTemp(t, "escala.csv", "servico,viatura,tipo\nS001,,URBANO\n")
	if _, err := LerEscalaCSV(p); err == nil {
		t.Error("aceitou um cabeçalho diferente do exato")
	}
}

func TestEscalaIncompativelComOEspacoPreferido(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	pref := "CAIS09" // só ARTICULADO e URBANO
	linhas := []LinhaEscala{{ServicoID: "S777", TipoViatura: "TURISMO", ComprimentoM: 4.5, EspacoPreferido: &pref}}
	err := ValidarEscala(topo, linhas)
	if err == nil || !strings.Contains(err.Error(), "S777") {
		t.Errorf("erro = %v; esperado incompatibilidade de tipo no serviço S777", err)
	}
}

func TestEscalaComComprimentoMaiorQueOEspaco(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	pref := "CAIS11" // 9 m
	linhas := []LinhaEscala{{ServicoID: "S778", TipoViatura: "MINI", ComprimentoM: 12, EspacoPreferido: &pref}}
	if err := ValidarEscala(topo, linhas); err == nil || !strings.Contains(err.Error(), "S778") {
		t.Errorf("erro = %v; esperado comprimento excessivo no serviço S778", err)
	}
}

func TestCenarioComDuracaoNulaFalha(t *testing.T) {
	p := escreverTemp(t, "cenario.json", `{"nome": "x", "duracao": "0s", "heartbeat": "30s"}`)
	if _, err := LerCenario(p); err == nil {
		t.Error("aceitou duração zero")
	}
}

func TestCenarioComPercentualForaDoIntervaloFalha(t *testing.T) {
	p := escreverTemp(t, "cenario.json", `{"nome": "x", "duracao": "15m", "heartbeat": "30s",
	  "falhas": {"duplicados_pct": 150}}`)
	if _, err := LerCenario(p); err == nil {
		t.Error("aceitou duplicados_pct = 150")
	}
}

func TestCenarioComCampoDesconhecidoFalha(t *testing.T) {
	p := escreverTemp(t, "cenario.json", `{"nome": "x", "duracao": "15m", "heartbeat": "30s", "duracaoo": "1m"}`)
	if _, err := LerCenario(p); err == nil {
		t.Error("aceitou um campo desconhecido (gralha no nome do campo)")
	}
}

func TestCenarioComOcupacaoEmEspacoInexistente(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	c := Cenario{Nome: "x", OcupacaoInicial: map[string]string{"CAIS99": "OCUPADO"}}
	if err := ValidarCenario(topo, c); err == nil || !strings.Contains(err.Error(), "CAIS99") {
		t.Errorf("erro = %v; esperado espaço CAIS99 inexistente", err)
	}
}

func TestSensorDesconhecidoNaoPodeExistirNaTopologia(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	c := Cenario{Nome: "x", Falhas: Falhas{SensorDesconhecido: []SensorDesconhecido{
		{FonteID: "SENSOR-CAIS01", EspacoID: "CAIS01"}}}}
	if err := ValidarCenario(topo, c); err == nil || !strings.Contains(err.Error(), "SENSOR-CAIS01") {
		t.Errorf("erro = %v; esperado sensor SENSOR-CAIS01 que já existe", err)
	}
}

func TestFalhaDeFonteTemDeExistirNaTopologia(t *testing.T) {
	topo, _ := LerTopologia(topologiaReal)
	c := Cenario{Nome: "x", Falhas: Falhas{FalhaFonte: []FalhaFonte{{FonteID: "SENSOR-LUG007"}, {FonteID: "SENSOR-NAO-EXISTE"}}}}
	if err := ValidarCenario(topo, c); err == nil || !strings.Contains(err.Error(), "SENSOR-NAO-EXISTE") {
		t.Errorf("erro = %v; esperado SENSOR-NAO-EXISTE", err)
	}
}

func TestCenarioComIntervaloDeEscalasInvalidoFalha(t *testing.T) {
	p := escreverTemp(t, "cenario.json", `{"nome": "x", "duracao": "15m", "heartbeat": "30s",
		"falhas": {"escalas_indisponivel": [{"desde": "7m", "ate": "5m"}]}}`)
	if _, err := LerCenario(p); err == nil {
		t.Fatal("um intervalo com ate anterior a desde devia falhar")
	}
}

func TestCenarioComIntervaloDeEscalasValidoCarrega(t *testing.T) {
	p := escreverTemp(t, "cenario.json", `{"nome": "x", "duracao": "15m", "heartbeat": "30s",
		"falhas": {"escalas_indisponivel": [{"desde": "5m", "ate": "7m"}]}}`)
	c, err := LerCenario(p)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(c.Falhas.EscalasIndisponivel); n != 1 {
		t.Fatalf("intervalos = %d; esperado 1", n)
	}
}
