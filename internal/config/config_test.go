package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestValoresPorOmissaoQuandoNaoDefinidos(t *testing.T) {
	t.Setenv("CHAVE_INEXISTENTE", "")
	if v := Texto("CHAVE_INEXISTENTE", "x"); v != "x" {
		t.Errorf("Texto = %q", v)
	}
	if v := Inteiro("CHAVE_INEXISTENTE", 7); v != 7 {
		t.Errorf("Inteiro = %d", v)
	}
	if v := Real("CHAVE_INEXISTENTE", 1.5); v != 1.5 {
		t.Errorf("Real = %v", v)
	}
	if v := Duracao("CHAVE_INEXISTENTE", time.Second); v != time.Second {
		t.Errorf("Duracao = %v", v)
	}
	if v := Booleano("CHAVE_INEXISTENTE", true); !v {
		t.Errorf("Booleano = %v", v)
	}
	if v := Lista("CHAVE_INEXISTENTE", []string{"a"}); len(v) != 1 || v[0] != "a" {
		t.Errorf("Lista = %v", v)
	}
}

func TestValoresInvalidosUsamAOmissao(t *testing.T) {
	t.Setenv("N", "dez")
	t.Setenv("R", "meio")
	t.Setenv("D", "cedo")
	t.Setenv("B", "talvez")
	if v := Inteiro("N", 10); v != 10 {
		t.Errorf("Inteiro inválido = %d, esperado 10", v)
	}
	if v := Real("R", 0.5); v != 0.5 {
		t.Errorf("Real inválido = %v", v)
	}
	if v := Duracao("D", time.Minute); v != time.Minute {
		t.Errorf("Duracao inválida = %v", v)
	}
	if v := Booleano("B", false); v {
		t.Errorf("Booleano inválido = %v", v)
	}
}

func TestValoresValidosSaoLidos(t *testing.T) {
	t.Setenv("N", " 42 ")
	t.Setenv("R", "2.5")
	t.Setenv("D", "750ms")
	t.Setenv("B", "sim")
	t.Setenv("L", " a , b,,c ")
	if v := Inteiro("N", 0); v != 42 {
		t.Errorf("Inteiro = %d", v)
	}
	if v := Real("R", 0); v != 2.5 {
		t.Errorf("Real = %v", v)
	}
	if v := Duracao("D", 0); v != 750*time.Millisecond {
		t.Errorf("Duracao = %v", v)
	}
	if v := Booleano("B", false); !v {
		t.Errorf("Booleano = %v", v)
	}
	if v := Lista("L", nil); len(v) != 3 || v[0] != "a" || v[1] != "b" || v[2] != "c" {
		t.Errorf("Lista = %q", v)
	}
}

func TestCarregarEnvNaoSobrepoeVariaveisExistentes(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, ".env")
	conteudo := "# comentário\nEXEMPLO_NOVO = valor-do-ficheiro\nEXEMPLO_EXISTENTE=do-ficheiro\n"
	if err := os.WriteFile(f, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EXEMPLO_NOVO", "")
	os.Unsetenv("EXEMPLO_NOVO")
	t.Setenv("EXEMPLO_EXISTENTE", "do-ambiente")
	CarregarEnv(f)
	if v := os.Getenv("EXEMPLO_NOVO"); v != "valor-do-ficheiro" {
		t.Errorf("EXEMPLO_NOVO = %q", v)
	}
	if v := os.Getenv("EXEMPLO_EXISTENTE"); v != "do-ambiente" {
		t.Errorf("EXEMPLO_EXISTENTE = %q; o ambiente tem prioridade sobre o .env", v)
	}
}

func TestCarregarComumUsaOmissoesDoMac(t *testing.T) {
	t.Setenv("KAFKA_BROKERS", "")
	t.Setenv("NIVEL_LOG", "")
	t.Setenv("PORTA_SAUDE", "")
	t.Setenv("INSTANCIA", "teste-1")
	c := CarregarComum("c1-aquisicao")
	if c.Servico != "c1-aquisicao" || c.Instancia != "teste-1" || c.NivelLog != "info" || c.PortaSaude != 0 {
		t.Errorf("CarregarComum = %+v", c)
	}
	if len(c.KafkaBrokers) != 1 || c.KafkaBrokers[0] != "localhost:9094" {
		t.Errorf("KafkaBrokers = %v", c.KafkaBrokers)
	}
}
