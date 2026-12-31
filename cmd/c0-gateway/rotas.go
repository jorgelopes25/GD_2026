package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
	"github.com/grupo4/pentagono-twinpark/web"
)

// limiteCorpo é o tamanho máximo de um corpo de pedido.
const limiteCorpo = 1 << 20

// Comandos é o que o C0 precisa para falar com os serviços. O gestor.Cliente cumpre-o.
type Comandos interface {
	Enviar(ctx context.Context, comando, utilizador string, params any) (mensagens.RespostaGestor, error)
}

// Dependencias são as peças que as rotas usam. Os testes trocam o Comandos por um falso.
type Dependencias struct {
	Comandos       Comandos
	Projecoes      LeitorProjecoes
	Difusor        *Difusor
	Relogio        relogio.Relogio
	Log            *slog.Logger
	TimeoutComando time.Duration
	// Exportações (T34): prazo de exportacao.criar (0: o normal) e volume onde o C6 deixa os ficheiros.
	TimeoutExportacao time.Duration
	DirExportacoes    string
	// Sessoes e Autenticador ficam a nil só com SEM_AUTENTICACAO=1 (desenvolvimento): tudo passa como GESTOR.
	Sessoes      *Sessoes
	Autenticador *Autenticador
	// TLS ligado: o cookie de sessão leva sempre Secure.
	TLS bool
	// Metricas: pedidos_http, latencia_http_<rota> e clientes_sse. Nil nos testes (não regista nada).
	Metricas *metricas.Registo
}

// chaveUtilizador guarda no contexto do pedido quem o fez.
type chaveUtilizador struct{}

// utilizadorDoDesenvolvimento é o utilizador usado quando a autenticação está desligada.
const utilizadorDoDesenvolvimento = "desenvolvimento"

func utilizadorDe(r *http.Request) string {
	if u, ok := r.Context().Value(chaveUtilizador{}).(string); ok {
		return u
	}
	return ""
}

// novoRouter monta as rotas da API e os ficheiros estáticos, com os cabeçalhos de segurança.
func novoRouter(d *Dependencias) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /saude", func(w http.ResponseWriter, r *http.Request) {
		escreverDados(w, http.StatusOK, json.RawMessage(`{"estado":"pronto"}`))
	})
	// Os ficheiros embebidos não têm data: sem no-cache, um browser podia ficar com o JS de uma versão anterior.
	estaticos := http.FileServer(http.FS(web.Ficheiros))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		estaticos.ServeHTTP(w, r)
	}))

	// Sessão.
	mux.HandleFunc("POST /api/sessao", d.entrar)
	mux.HandleFunc("DELETE /api/sessao", d.exigirSessao(d.exigirCSRF(d.sair)))
	mux.HandleFunc("GET /api/eu", d.exigirSessao(d.eu))

	// Leitura (projeções).
	mux.HandleFunc("GET /api/estado", d.exigir(d.estado))
	mux.HandleFunc("GET /api/topologia", d.exigir(d.projecao("CONFIGURACAO")))
	mux.HandleFunc("GET /api/alocacoes", d.exigir(d.projecaoFiltrada("ATRIBUICAO", "estado", "estado")))
	mux.HandleFunc("GET /api/alertas", d.exigir(d.projecaoFiltrada("ALERTA", "estado", "estado")))
	mux.HandleFunc("GET /api/previsoes", d.exigir(d.projecao("PREVISAO")))
	mux.HandleFunc("GET /api/indicadores", d.exigir(d.projecao("INDICADOR")))
	mux.HandleFunc("GET /api/condutor/{servico_id}", d.condutor)
	mux.HandleFunc("GET /api/stream", d.exigir(d.stream))

	// Escrita (comandos do Gestor).
	mux.HandleFunc("POST /api/topologia/{tipo}", d.exigir(d.gravarElemento))
	mux.HandleFunc("PUT /api/topologia/{tipo}/{id}", d.exigir(d.atualizarElemento))
	mux.HandleFunc("DELETE /api/topologia/{tipo}/{id}", d.exigir(d.removerElemento))
	mux.HandleFunc("POST /api/alocacoes/{id}/confirmar", d.exigir(d.comando("alocacao.confirmar_realocacao", http.StatusOK, idEm("atribuicao_id"))))
	mux.HandleFunc("POST /api/alocacoes/{id}/rejeitar", d.exigir(d.comando("alocacao.rejeitar_realocacao", http.StatusOK, idEm("atribuicao_id"))))
	mux.HandleFunc("POST /api/alertas/{id}/reconhecer", d.exigir(d.comando("alertas.reconhecer", http.StatusOK, idEm("alerta_id"))))
	mux.HandleFunc("GET /api/regras", d.exigir(d.comando("regras.listar", http.StatusOK, semParametros)))
	mux.HandleFunc("POST /api/regras", d.exigir(d.comando("regras.gravar", http.StatusCreated, corpoEm("regra"))))
	mux.HandleFunc("PUT /api/regras/{id}", d.exigir(d.comando("regras.gravar", http.StatusOK, idECorpo("id", "regra"))))
	mux.HandleFunc("GET /api/anomalias", d.exigir(d.comando("indicadores.listar_anomalias", http.StatusOK, filtrosAnomalias)))
	mux.HandleFunc("POST /api/exportacoes", d.exigir(d.comPrazoLongo().comando("exportacao.criar", http.StatusCreated, corpoComo)))
	mux.HandleFunc("GET /api/exportacoes/{id}/ficheiro", d.exigir(d.ficheiroExportacao))
	mux.HandleFunc("GET /api/simulacoes", d.exigir(d.comando("simulacao.listar", http.StatusOK, semParametros)))
	mux.HandleFunc("POST /api/simulacoes", d.exigir(d.comando("simulacao.criar_cenario", http.StatusCreated, corpoComo)))
	mux.HandleFunc("POST /api/simulacoes/referencias", d.exigir(d.comPrazoLongo().comando("simulacao.criar_referencia", http.StatusCreated, corpoComo)))
	mux.HandleFunc("GET /api/simulacoes/comparacao", d.exigir(d.comando("simulacao.comparar", http.StatusOK, parDeCenarios)))
	mux.HandleFunc("GET /api/simulacoes/{id}", d.exigir(d.comando("simulacao.obter", http.StatusOK, idEm("cenario_id"))))
	mux.HandleFunc("POST /api/simulacoes/{id}/executar", d.exigir(d.comando("simulacao.executar", http.StatusAccepted, idEm("cenario_id"))))

	if d.Metricas != nil && d.Difusor != nil {
		d.Metricas.Valor("clientes_sse", func() int64 { return int64(d.Difusor.Subscritores()) })
	}
	return cabecalhos(limitar(medir(d.Metricas, mux)))
}

// medir conta os pedidos HTTP e a latência por rota (o padrão que o ServeMux escolheu, que só se conhece depois de
// encaminhar). O SSE fica fora da latência: a ligação dura enquanto o Gestor tiver a página aberta.
func medir(reg *metricas.Registo, mux *http.ServeMux) http.Handler {
	if reg == nil {
		return mux
	}
	pedidos := reg.Contador("pedidos_http")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		mux.ServeHTTP(w, r)
		pedidos.Inc()
		if r.Pattern == "GET /api/stream" {
			return
		}
		reg.Latencia("latencia_http_" + nomeRota(r.Pattern)).Observar(time.Since(inicio))
	})
}

// nomeRota torna um padrão do ServeMux num nome de métrica: "POST /api/alocacoes/{id}/confirmar" →
// "post_api_alocacoes_id_confirmar". Os ficheiros estáticos ("GET /") ficam em "estaticos"; sem rota, "sem_rota".
func nomeRota(padrao string) string {
	switch padrao {
	case "":
		return "sem_rota"
	case "GET /":
		return "estaticos"
	}
	r := strings.NewReplacer(" ", "_", "/", "_", "{", "", "}", "", ".", "_")
	nome := strings.ToLower(r.Replace(padrao))
	for strings.Contains(nome, "__") {
		nome = strings.ReplaceAll(nome, "__", "_")
	}
	return strings.Trim(nome, "_")
}

// cabecalhos põe os cabeçalhos de segurança em todas as respostas.
func cabecalhos(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

// limitar impõe o tamanho máximo do corpo; quem lê o corpo recebe 413 se passar do limite.
func limitar(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limiteCorpo)
		h.ServeHTTP(w, r)
	})
}

// lerCorpo lê um corpo JSON (objeto ou lista). Devolve 413 ou 400 com a mensagem certa.
func lerCorpo(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		var grande *http.MaxBytesError
		if errors.As(err, &grande) {
			escreverErro(w, http.StatusRequestEntityTooLarge, "INVALIDO", "corpo acima de 1 MiB")
			return nil, false
		}
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "não foi possível ler o corpo")
		return nil, false
	}
	if !json.Valid(b) || len(b) == 0 {
		escreverErro(w, http.StatusBadRequest, "INVALIDO", "o corpo tem de ser JSON")
		return nil, false
	}
	return b, true
}

// comando devolve um handler que envia um comando com os parâmetros que a função monta a partir do pedido.
// sucesso é o estado HTTP da resposta com sucesso. O prazo é TIMEOUT_COMANDO: sem resposta a tempo, 504.
func (d *Dependencias) comando(nome string, sucesso int, params func(http.ResponseWriter, *http.Request) (any, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := params(w, r)
		if !ok {
			return
		}
		resp, ok := d.enviarComando(w, r, nome, p)
		if !ok {
			return
		}
		escreverDados(w, sucesso, resp.Dados)
	}
}

// Montadores de parâmetros. Cada um devolve falso (e já escreveu o erro) se o pedido não for aceitável.

func semParametros(http.ResponseWriter, *http.Request) (any, bool) { return map[string]any{}, true }

// corpoComo envia o corpo tal como veio (já validado como JSON).
func corpoComo(w http.ResponseWriter, r *http.Request) (any, bool) {
	b, ok := lerCorpo(w, r)
	return b, ok
}

// corpoEm envia o corpo dentro de um campo com o nome dado.
func corpoEm(campo string) func(http.ResponseWriter, *http.Request) (any, bool) {
	return func(w http.ResponseWriter, r *http.Request) (any, bool) {
		b, ok := lerCorpo(w, r)
		return map[string]json.RawMessage{campo: b}, ok
	}
}

// idEm envia o {id} do caminho dentro de um campo com o nome dado.
func idEm(campo string) func(http.ResponseWriter, *http.Request) (any, bool) {
	return func(w http.ResponseWriter, r *http.Request) (any, bool) {
		return map[string]string{campo: r.PathValue("id")}, true
	}
}

// idECorpo envia o {id} do caminho e o corpo, em dois campos.
func idECorpo(campoId, campoCorpo string) func(http.ResponseWriter, *http.Request) (any, bool) {
	return func(w http.ResponseWriter, r *http.Request) (any, bool) {
		b, ok := lerCorpo(w, r)
		return map[string]any{campoId: r.PathValue("id"), campoCorpo: json.RawMessage(b)}, ok
	}
}

// parDeCenarios lê ?a= e ?b= para simulacao.comparar. O C7 recusa os que faltarem.
func parDeCenarios(_ http.ResponseWriter, r *http.Request) (any, bool) {
	q := r.URL.Query()
	return map[string]string{"cenario_a": q.Get("a"), "cenario_b": q.Get("b")}, true
}

// filtrosAnomalias lê os filtros da query string (fonte, motivo, desde, ate em RFC 3339, limite) para os
// parâmetros de indicadores.listar_anomalias. Os ausentes ficam de fora; os mal escritos são 400.
func filtrosAnomalias(w http.ResponseWriter, r *http.Request) (any, bool) {
	q := r.URL.Query()
	var p acessobd.ListarAnomaliasParams
	if v := q.Get("fonte"); v != "" {
		p.FonteID = &v
	}
	if v := q.Get("motivo"); v != "" {
		p.Motivo = &v
	}
	for _, f := range []struct {
		nome    string
		destino **time.Time
	}{{"desde", &p.Desde}, {"ate", &p.Ate}} {
		v := q.Get(f.nome)
		if v == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			escreverErro(w, http.StatusBadRequest, "INVALIDO", f.nome+" tem de ser uma data RFC 3339, ex. 2026-12-28T10:00:00Z")
			return nil, false
		}
		*f.destino = &t
	}
	if v := q.Get("limite"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > acessobd.LimiteAnomaliasMaximo {
			escreverErro(w, http.StatusBadRequest, "INVALIDO", "limite tem de ser um inteiro entre 1 e 500")
			return nil, false
		}
		p.Limite = n
	}
	return p, true
}
