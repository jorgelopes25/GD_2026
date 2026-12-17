// Package config lê a configuração dos serviços a partir de variáveis de ambiente.
// Os valores por omissão funcionam em `go run` no Mac (KAFKA_BROKERS=localhost:9094).
package config

import (
	"bufio"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// CarregarEnv lê pares CHAVE=VALOR de um ficheiro (por exemplo .env) e define as variáveis que ainda não existem.
// Se o ficheiro não existir, não faz nada.
func CarregarEnv(caminho string) {
	f, err := os.Open(caminho)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		linha := strings.TrimSpace(s.Text())
		if linha == "" || strings.HasPrefix(linha, "#") {
			continue
		}
		if k, v, ok := strings.Cut(linha, "="); ok {
			if _, existe := os.LookupEnv(strings.TrimSpace(k)); !existe {
				os.Setenv(strings.TrimSpace(k), strings.TrimSpace(v))
			}
		}
	}
}

// Texto devolve a variável, ou a omissão se estiver vazia ou não existir.
func Texto(chave, omissao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return omissao
}

// Inteiro devolve a variável como inteiro. Um valor inválido regista um aviso e usa a omissão.
func Inteiro(chave string, omissao int) int {
	bruto := os.Getenv(chave)
	if bruto == "" {
		return omissao
	}
	v, err := strconv.Atoi(strings.TrimSpace(bruto))
	if err != nil {
		slog.Warn("valor inteiro inválido; a usar a omissão", "chave", chave, "valor", bruto, "omissao", omissao)
		return omissao
	}
	return v
}

// Real devolve a variável como número decimal. Um valor inválido regista um aviso e usa a omissão.
func Real(chave string, omissao float64) float64 {
	bruto := os.Getenv(chave)
	if bruto == "" {
		return omissao
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(bruto), 64)
	if err != nil {
		slog.Warn("valor real inválido; a usar a omissão", "chave", chave, "valor", bruto, "omissao", omissao)
		return omissao
	}
	return v
}

// Duracao devolve a variável como duração Go (ex.: "500ms", "10s"). Um valor inválido regista um aviso e usa a omissão.
func Duracao(chave string, omissao time.Duration) time.Duration {
	bruto := os.Getenv(chave)
	if bruto == "" {
		return omissao
	}
	v, err := time.ParseDuration(strings.TrimSpace(bruto))
	if err != nil {
		slog.Warn("duração inválida; a usar a omissão", "chave", chave, "valor", bruto, "omissao", omissao)
		return omissao
	}
	return v
}

// Booleano aceita true/false, 1/0, sim/não. Um valor inválido regista um aviso e usa a omissão.
func Booleano(chave string, omissao bool) bool {
	bruto := strings.ToLower(strings.TrimSpace(os.Getenv(chave)))
	switch bruto {
	case "":
		return omissao
	case "1", "true", "sim", "yes":
		return true
	case "0", "false", "nao", "não", "no":
		return false
	}
	slog.Warn("booleano inválido; a usar a omissão", "chave", chave, "valor", bruto, "omissao", omissao)
	return omissao
}

// Lista separa a variável por vírgulas, sem espaços à volta de cada item.
func Lista(chave string, omissao []string) []string {
	bruto := os.Getenv(chave)
	if strings.TrimSpace(bruto) == "" {
		return omissao
	}
	var itens []string
	for _, parte := range strings.Split(bruto, ",") {
		if p := strings.TrimSpace(parte); p != "" {
			itens = append(itens, p)
		}
	}
	if len(itens) == 0 {
		return omissao
	}
	return itens
}

// Comum são as variáveis que todos os serviços partilham.
type Comum struct {
	Servico      string
	Instancia    string
	NivelLog     string
	KafkaBrokers []string
	PortaSaude   int
}

// CarregarComum lê o .env (se existir) e devolve as variáveis comuns.
// INSTANCIA, se não estiver definida, é o hostname do contentor.
func CarregarComum(servico string) Comum {
	CarregarEnv(".env")
	instancia := Texto("INSTANCIA", "")
	if instancia == "" {
		if h, err := os.Hostname(); err == nil {
			instancia = h
		} else {
			instancia = "desconhecida"
		}
	}
	return Comum{
		Servico:      servico,
		Instancia:    instancia,
		NivelLog:     Texto("NIVEL_LOG", "info"),
		KafkaBrokers: Lista("KAFKA_BROKERS", []string{"localhost:9094"}),
		PortaSaude:   Inteiro("PORTA_SAUDE", 0),
	}
}
