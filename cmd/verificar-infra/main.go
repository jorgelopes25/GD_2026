// verificar-infra confirma que o Kafka e as duas instâncias MySQL estão acessíveis a partir do Mac.
//
//	go run ./cmd/verificar-infra
//
// Lê as palavras-passe de .env, ou de variáveis de ambiente com o mesmo nome.
package main

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/twmb/franz-go/pkg/kadm"

	"github.com/grupo4/pentagono-twinpark/internal/kafka"
)

func main() {
	carregarEnv(".env")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	ok := verificarKafka(ctx, valor("KAFKA_BROKERS", "localhost:9094"))
	ok = verificarMySQL(ctx, "MySQL operacional (c9)",
		fmt.Sprintf("c9:%s@tcp(localhost:3306)/estado_virtual", valor("C9_DB_PASSWORD", "")),
		"estado_virtual", "topologia", "alocacao", "previsao", "indicadores", "leitura") && ok
	ok = verificarMySQL(ctx, "MySQL simulação (c7)",
		fmt.Sprintf("c7:%s@tcp(localhost:3307)/simulacao", valor("C7_DB_PASSWORD", "")),
		"simulacao") && ok

	if !ok {
		os.Exit(1)
	}
	fmt.Println("\nInfraestrutura pronta.")
}

func verificarKafka(ctx context.Context, brokers string) bool {
	cl, err := kafka.Config{Brokers: strings.Split(brokers, ","), Origem: "verificar-infra", Instancia: "anfitriao",
		Utilizador: kafka.UtilizadorAdmin}.NovoCliente()
	if err != nil {
		fmt.Println("✗ Kafka:", err)
		return false
	}
	defer cl.Close()
	topicos, err := kadm.NewClient(cl).ListTopics(ctx)
	if err != nil {
		fmt.Println("✗ Kafka:", err)
		return false
	}
	nomes := make([]string, 0, len(topicos))
	for nome := range topicos {
		nomes = append(nomes, nome)
	}
	sort.Strings(nomes)
	fmt.Printf("✓ Kafka em %s — %d tópicos\n", brokers, len(nomes))
	for _, n := range nomes {
		fmt.Printf("    %-22s %d partições\n", n, len(topicos[n].Partitions))
	}
	return len(nomes) > 0
}

func verificarMySQL(ctx context.Context, nome, dsn string, esquemas ...string) bool {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		fmt.Printf("✗ %s: %v\n", nome, err)
		return false
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		fmt.Printf("✗ %s: %v\n", nome, err)
		return false
	}
	fmt.Printf("✓ %s\n", nome)
	for _, e := range esquemas {
		var n int
		err := db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ?", e).Scan(&n)
		if err != nil {
			fmt.Printf("    ✗ %s: %v\n", e, err)
			return false
		}
		fmt.Printf("    %-15s %d tabelas\n", e, n)
	}
	return true
}

// carregarEnv lê um ficheiro .env simples (CHAVE=valor) sem substituir variáveis já definidas.
func carregarEnv(caminho string) {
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
			if _, existe := os.LookupEnv(k); !existe {
				os.Setenv(strings.TrimSpace(k), strings.TrimSpace(v))
			}
		}
	}
}

func valor(chave, omissao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return omissao
}
