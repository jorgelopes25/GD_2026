package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Resumo são os percentis de uma série de latências (método do ponto mais próximo acima, como internal/metricas).
type Resumo struct {
	N                  int
	P50, P95, P99, Max time.Duration
}

// resumir calcula os percentis de todas as amostras (sem limite de amostras, ao contrário do /metricas).
func resumir(amostras []time.Duration) Resumo {
	if len(amostras) == 0 {
		return Resumo{}
	}
	o := append([]time.Duration(nil), amostras...)
	sort.Slice(o, func(i, j int) bool { return o[i] < o[j] })
	p := func(q float64) time.Duration {
		i := int(math.Ceil(q/100*float64(len(o)))) - 1
		return o[max(0, min(i, len(o)-1))]
	}
	return Resumo{N: len(o), P50: p(50), P95: p(95), P99: p(99), Max: o[len(o)-1]}
}

// Objetivo é um limite do RNF01 e o resultado medido.
type Objetivo struct {
	Descricao string
	Limite    string
	Medido    string
	Cumpre    bool
	Nota      string
}

// Ambiente descreve onde a medição correu.
type Ambiente struct {
	Data             time.Time
	SistemaOperativo string
	CPUsAnfitriao    int
	Docker           string // versão do Docker e recursos da VM
	ReplicasC9       int
	JanelaOrdenacao  time.Duration
}

// Resultado é tudo o que a medição apurou.
type Resultado struct {
	Ambiente     Ambiente
	Taxa         float64
	Duracao      time.Duration
	TaxaReal     float64 // eventos aceites por segundo, medidos
	Enviados     int     // POST /eventos feitos
	Aceites      int     // 202
	Recusados    int     // erro de rede ou estado diferente de 202
	Validados    int     // vistos em eventos-validados
	ComEstado    int     // com estado publicado pelo C2 (mudaram o espaço)
	NaBD         int     // linhas em estado_virtual.evento_processado
	Total        Resumo  // recebido_em → estado publicado
	C1           Resumo  // recebido_em → publicado em eventos-validados (inclui a janela de ordenação)
	C2           Resumo  // publicado em eventos-validados → estado publicado
	Leitura      Resumo  // GET /api/estado
	ErrosLeitura int
	Metricas     map[string]map[string]any // /metricas por serviço (instância)
}

// Perdidos são os eventos aceites pelo C1 que não ficaram registados pelo C2.
func (r Resultado) Perdidos() int { return max(0, r.Aceites-r.NaBD) }

// objetivos compara o resultado com o objetivo da T37 e com a proposta que desconta a janela de ordenação.
func objetivos(r Resultado) []Objetivo {
	janela := r.Ambiente.JanelaOrdenacao
	limiteTotal := janela + time.Second
	return []Objetivo{
		{
			Descricao: "p95 de `recebido_em → estado publicado` (objetivo da T37)",
			Limite:    "< 1 s", Medido: ms(r.Total.P95), Cumpre: r.Total.N > 0 && r.Total.P95 < time.Second,
			Nota: fmt.Sprintf("impossível por construção: o C1 retém cada evento %s (JANELA_ORDENACAO) para o reordenar", janela),
		},
		{
			Descricao: "p95 de `recebido_em → estado publicado` (proposta: janela + 1 s)",
			Limite:    "< " + limiteTotal.String(), Medido: ms(r.Total.P95), Cumpre: r.Total.N > 0 && r.Total.P95 < limiteTotal,
		},
		{
			Descricao: "p95 de `publicado em eventos-validados → estado publicado` (o que o gémeo acrescenta)",
			Limite:    "< 1 s", Medido: ms(r.C2.P95), Cumpre: r.C2.N > 0 && r.C2.P95 < time.Second,
		},
		{
			Descricao: "p95 de `GET /api/estado`",
			Limite:    "< 200 ms", Medido: ms(r.Leitura.P95), Cumpre: r.Leitura.N > 0 && r.Leitura.P95 < 200*time.Millisecond,
		},
		{
			Descricao: "eventos perdidos (aceites pelo C1 e sem registo no C2)",
			Limite:    "0", Medido: fmt.Sprint(r.Perdidos()), Cumpre: r.Aceites > 0 && r.Perdidos() == 0,
		},
	}
}

func ms(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

func simNao(b bool) string {
	if b {
		return "cumpre"
	}
	return "**não cumpre**"
}

// tabelaLatencias escreve uma linha por série.
func tabelaLatencias(sb *strings.Builder, linhas []struct {
	nome string
	r    Resumo
}) {
	sb.WriteString("| Medida | n | p50 | p95 | p99 | máx. |\n|---|---|---|---|---|---|\n")
	for _, l := range linhas {
		fmt.Fprintf(sb, "| %s | %d | %s | %s | %s | %s |\n", l.nome, l.r.N, ms(l.r.P50), ms(l.r.P95), ms(l.r.P99), ms(l.r.Max))
	}
}

// metricaServico tira uma latência do /metricas de um serviço (o resumo que internal/metricas devolve).
func metricaServico(m map[string]any, nome string) string {
	v, ok := m[nome].(map[string]any)
	if !ok {
		return "—"
	}
	f := func(k string) string {
		if x, ok := v[k].(float64); ok {
			return fmt.Sprintf("%.1f", x)
		}
		return "?"
	}
	return fmt.Sprintf("n=%v · p50 %s · p95 %s · p99 %s · máx. %s ms", v["n"], f("p50_ms"), f("p95_ms"), f("p99_ms"), f("max_ms"))
}

// p50Servico devolve o p50 de uma latência do /metricas da primeira instância de um serviço.
func p50Servico(metricas map[string]map[string]any, servico, nome string) (time.Duration, bool) {
	m, ok := metricas[servico+"-1"]
	if !ok {
		return 0, false
	}
	v, ok := m[nome].(map[string]any)
	if !ok {
		return 0, false
	}
	p, ok := v["p50_ms"].(float64)
	return time.Duration(p * float64(time.Millisecond)), ok
}

// Markdown escreve o relatório docs/desempenho.md.
func Markdown(r Resultado) string {
	var sb strings.Builder
	a := r.Ambiente
	sb.WriteString("# Desempenho do estado virtual (RNF01)\n\n")
	sb.WriteString("> Gerado por `cmd/medir-desempenho` (T37). Volta a gerar-se com o comando da secção 6; a análise da secção 5 é calculada a partir dos números.\n\n")

	sb.WriteString("## 1. Ambiente\n\n| Item | Valor |\n|---|---|\n")
	fmt.Fprintf(&sb, "| Data | %s |\n", a.Data.UTC().Format("2006-01-02 15:04 UTC"))
	fmt.Fprintf(&sb, "| Anfitrião | %s, %d CPU |\n", a.SistemaOperativo, a.CPUsAnfitriao)
	fmt.Fprintf(&sb, "| Docker | %s |\n", a.Docker)
	fmt.Fprintf(&sb, "| Réplicas do C9 | %d |\n", a.ReplicasC9)
	fmt.Fprintf(&sb, "| Janela de ordenação do C1 | %s |\n", a.JanelaOrdenacao)
	fmt.Fprintf(&sb, "| Carga | %.0f eventos/s durante %s (OCUPACAO/LIBERTACAO alternados nos 40 lugares, por HTTP ao C1); `GET /api/estado` a 5 pedidos/s |\n\n", r.Taxa, r.Duracao)

	sb.WriteString("## 2. Objetivos e resultado\n\n| Objetivo | Limite | Medido | Resultado |\n|---|---|---|---|\n")
	for _, o := range objetivos(r) {
		res := simNao(o.Cumpre)
		if o.Nota != "" {
			res += " — " + o.Nota
		}
		fmt.Fprintf(&sb, "| %s | %s | %s | %s |\n", o.Descricao, o.Limite, o.Medido, res)
	}

	sb.WriteString("\n## 3. Latências medidas pelo cliente\n\n")
	sb.WriteString("Instantes tirados dos envelopes Kafka (`criado_em`) e do `recebido_em` do C1, todos do relógio dos contentores. A latência do `GET` é medida no anfitrião.\n\n")
	tabelaLatencias(&sb, []struct {
		nome string
		r    Resumo
	}{
		{"`recebido_em → estado publicado` (total)", r.Total},
		{"C1: `recebido_em → eventos-validados`", r.C1},
		{"C2: `eventos-validados → estado publicado`", r.C2},
		{"`GET /api/estado`", r.Leitura},
	})

	sb.WriteString("\n## 4. Eventos\n\n| Contagem | Valor |\n|---|---|\n")
	fmt.Fprintf(&sb, "| Enviados ao C1 | %d (%.1f/s aceites) |\n", r.Enviados, r.TaxaReal)
	fmt.Fprintf(&sb, "| Aceites (202) | %d |\n", r.Aceites)
	fmt.Fprintf(&sb, "| Recusados ou com erro de rede | %d |\n", r.Recusados)
	fmt.Fprintf(&sb, "| Publicados em `eventos-validados` | %d |\n", r.Validados)
	fmt.Fprintf(&sb, "| Com estado publicado pelo C2 | %d |\n", r.ComEstado)
	fmt.Fprintf(&sb, "| Registados em `evento_processado` | %d |\n", r.NaBD)
	fmt.Fprintf(&sb, "| Perdidos | %d |\n", r.Perdidos())
	fmt.Fprintf(&sb, "| Erros em `GET /api/estado` | %d |\n", r.ErrosLeitura)

	sb.WriteString("\n## 5. Onde está o tempo\n\n")
	if r.Total.N > 0 {
		fmt.Fprintf(&sb, "- **C1** (p50 %s): a janela de ordenação (%s, libertada a cada %s) explica quase tudo; a validação e a publicação são o resto.\n",
			ms(r.C1.P50), a.JanelaOrdenacao, a.JanelaOrdenacao/4)
		fmt.Fprintf(&sb, "- **C2** (p50 %s, p95 %s): consumir `eventos-validados`, gravar a transição no C9 por `pedidos-bd`/`respostas-bd` e publicar o estado.\n",
			ms(r.C2.P50), ms(r.C2.P95))
		if c9, ok := p50Servico(r.Metricas, "c2-estado-virtual", "latencia_c9"); ok {
			resto := r.C2.P50 - c9
			fmt.Fprintf(&sb, "  - Ida e volta ao C9 (`latencia_c9` do C2): p50 %s. O resto do p50 do C2 (cerca de %s) é o trânsito no Kafka entre o C1 e o C2 e a publicação do estado.\n",
				ms(c9), ms(max(0, resto)))
		}
	}
	sb.WriteString("\nMétricas dos serviços no fim da medição (`/metricas`; cada latência guarda as últimas 10 000 amostras, que incluem o arranque):\n\n| Serviço | Métrica | Valor |\n|---|---|---|\n")
	nomes := make([]string, 0, len(r.Metricas))
	for n := range r.Metricas {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	interessam := map[string][]string{
		"c1-aquisicao":      {"latencia_rececao_publicacao"},
		"c2-estado-virtual": {"latencia_evento_estado", "latencia_c9"},
		"c9-acesso-dados":   {"latencia_transacao"},
		"c0-gateway":        {"latencia_http_get_api_estado"},
	}
	for _, n := range nomes {
		for prefixo, metricasServico := range interessam {
			if !strings.HasPrefix(n, prefixo) {
				continue
			}
			for _, m := range metricasServico {
				fmt.Fprintf(&sb, "| %s | `%s` | %s |\n", n, m, metricaServico(r.Metricas[n], m))
			}
			if prefixo == "c9-acesso-dados" {
				fmt.Fprintf(&sb, "| %s | `pedidos_estado.registar_transicao` | %v |\n", n, r.Metricas[n]["pedidos_estado.registar_transicao"])
			}
		}
	}

	sb.WriteString("\n## 6. Como repetir\n\n```bash\n")
	sb.WriteString("docker compose up -d --build     # sem o simulador: a carga é só a do medidor\n")
	fmt.Fprintf(&sb, "go run ./cmd/medir-desempenho --taxa %.0f --duracao %s --saida docs/desempenho.md\n```\n", r.Taxa, r.Duracao)
	return sb.String()
}
