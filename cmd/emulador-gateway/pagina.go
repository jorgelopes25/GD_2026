package main

import (
	"context"
	"encoding/json"
	"html/template"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// maxCorpo: um comando é pequeno.
const maxCorpo = 16 << 10

// Painel é o que um painel está a mostrar.
type Painel struct {
	AtuadorID string                      `json:"atuador_id"`
	ComandoID string                      `json:"comando_id"`
	Estado    mensagens.EstadoSinalizacao `json:"estado"`
	Texto     string                      `json:"texto"`
	Versao    int64                       `json:"versao"`
	Hora      time.Time                   `json:"hora"`
}

// Gateway guarda os painéis e simula a rede: atraso e falhas.
type Gateway struct {
	rel      relogio.Relogio
	falhaPct int
	atraso   time.Duration
	log      *slog.Logger

	mu      sync.Mutex
	rng     *rand.Rand
	paineis map[string]Painel
}

// NovoGateway cria o gateway sem painéis.
func NovoGateway(rel relogio.Relogio, rng *rand.Rand, falhaPct int, atraso time.Duration, log *slog.Logger) *Gateway {
	return &Gateway{rel: rel, falhaPct: falhaPct, atraso: atraso, log: log, rng: rng, paineis: map[string]Painel{}}
}

// Rotas: POST /paineis/{id}, GET /paineis, GET /.
func (g *Gateway) Rotas() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /paineis/{id}", g.receber)
	mux.HandleFunc("GET /paineis", g.listarJSON)
	mux.HandleFunc("GET /{$}", g.pagina)
	return mux
}

// sortear devolve o atraso deste pedido (ATRASO_MS ± 50 %) e se falha.
func (g *Gateway) sortear() (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.atraso
	if d > 0 {
		d = d/2 + time.Duration(g.rng.Int64N(int64(d)+1))
	}
	return d, g.rng.IntN(100) < g.falhaPct
}

func (g *Gateway) receber(w http.ResponseWriter, r *http.Request) {
	var c struct {
		ComandoID string                      `json:"comando_id"`
		Estado    mensagens.EstadoSinalizacao `json:"estado"`
		Texto     string                      `json:"texto"`
		Versao    int64                       `json:"versao"`
	}
	id := r.PathValue("id")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCorpo)).Decode(&c); err != nil || !c.Estado.Valido() || id == "" || len(id) > 64 ||
		len(c.Texto) > 64 {
		http.Error(w, "comando inválido", http.StatusBadRequest)
		return
	}
	atraso, falha := g.sortear()
	if err := esperar(r.Context(), g.rel, atraso); err != nil {
		return
	}
	if falha {
		g.log.Info("falha simulada", "atuador", id, "comando", c.ComandoID)
		http.Error(w, "gateway indisponível (falha simulada)", http.StatusServiceUnavailable)
		return
	}
	g.mu.Lock()
	g.paineis[id] = Painel{AtuadorID: id, ComandoID: c.ComandoID, Estado: c.Estado, Texto: c.Texto, Versao: c.Versao, Hora: g.rel.Agora()}
	g.mu.Unlock()
	g.log.Info("painel atualizado", "atuador", id, "estado", c.Estado, "texto", c.Texto, "versao", c.Versao)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"estado_lido": c.Estado})
}

func esperar(ctx context.Context, rel relogio.Relogio, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-rel.Apos(d):
		return nil
	}
}

// Paineis devolve os painéis por atuador_id.
func (g *Gateway) Paineis() []Painel {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]Painel, 0, len(g.paineis))
	for _, p := range g.paineis {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AtuadorID < out[j].AtuadorID })
	return out
}

func (g *Gateway) listarJSON(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(g.Paineis())
}

var modelo = template.Must(template.New("p").Funcs(template.FuncMap{
	"hora": func(t time.Time) string { return t.UTC().Format("15:04:05") },
}).Parse(`<!DOCTYPE html>
<html lang="pt">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="2">
<title>Painéis de sinalização (emulador)</title>
<style>
body { font-family: system-ui, sans-serif; margin: 2rem; color: #1d2430; }
table { border-collapse: collapse; min-width: 40rem; }
th, td { padding: .5rem 1rem; border-bottom: 1px solid #d5dae1; text-align: left; }
td.estado { font-weight: 600; color: #fff; text-align: center; }
.LIVRE { background: #2e7d32; } .ATRIBUIDO { background: #1565c0; } .OCUPADO { background: #6d4c41; } .ALERTA { background: #c62828; }
p { color: #5a6472; }
</style>
</head>
<body>
<h1>Painéis de sinalização</h1>
<p>Emulador do gateway: atualiza a cada 2 s. Só recebe estados de painel; não há cancelas nem barreiras (RNF12).</p>
<table>
<thead><tr><th>Painel</th><th>Estado</th><th>Texto</th><th>Versão</th><th>Hora (UTC)</th></tr></thead>
<tbody>
{{range .}}<tr><td>{{.AtuadorID}}</td><td class="estado {{.Estado}}">{{.Estado}}</td><td>{{.Texto}}</td><td>{{.Versao}}</td><td>{{hora .Hora}}</td></tr>
{{else}}<tr><td colspan="5">Ainda nenhum comando recebido.</td></tr>
{{end}}</tbody>
</table>
</body>
</html>
`))

func (g *Gateway) pagina(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	modelo.Execute(w, g.Paineis())
}
