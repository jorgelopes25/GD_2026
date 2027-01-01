package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
	"github.com/grupo4/pentagono-twinpark/internal/metricas"
	"github.com/grupo4/pentagono-twinpark/internal/relogio"
)

// repoMemoria é um Repositorio em memória.
type repoMemoria struct {
	mu          sync.Mutex
	refs        map[string]Referencia
	cenarios    []Cenario
	seq         int64
	falhaGravar error
}

func (r *repoMemoria) indice(id string) int {
	for i := range r.cenarios {
		if r.cenarios[i].CenarioID == id {
			return i
		}
	}
	return -1
}
func (r *repoMemoria) GravarReferencia(_ context.Context, ref Referencia) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refs[ref.ReferenciaID] = ref
	return nil
}
func (r *repoMemoria) ObterReferencia(_ context.Context, id string) (Referencia, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ref, ok := r.refs[id]; ok {
		return ref, nil
	}
	return Referencia{}, errNaoEncontrado
}
func (r *repoMemoria) ListarReferencias(context.Context) ([]Referencia, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Referencia{}
	for _, ref := range r.refs {
		out = append(out, ref)
	}
	return out, nil
}
func (r *repoMemoria) GravarCenario(_ context.Context, c Cenario) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.indice(c.CenarioID) >= 0 {
		return errConflito
	}
	r.cenarios = append(r.cenarios, c)
	return nil
}
func (r *repoMemoria) ObterCenario(_ context.Context, id string) (Cenario, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.indice(id); i >= 0 {
		return r.cenarios[i], nil
	}
	return Cenario{}, errNaoEncontrado
}
func (r *repoMemoria) ListarCenarios(_ context.Context, ref string) ([]Cenario, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Cenario{}
	for _, c := range r.cenarios {
		if ref == "" || c.ReferenciaID == ref {
			if c.Resultado != nil {
				copia := *c.Resultado
				c.Resultado = &copia
			}
			out = append(out, c)
		}
	}
	return out, nil
}
func (r *repoMemoria) UltimaVersao(_ context.Context, base string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := 0
	for _, c := range r.cenarios {
		if sufixoVersao.ReplaceAllString(c.CenarioID, "") == base {
			v = max(v, c.Versao)
		}
	}
	return v, nil
}
func (r *repoMemoria) mudar(id, estado string) {
	r.cenarios[r.indice(id)].Estado = estado
}
func (r *repoMemoria) IniciarExecucao(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cenarios[r.indice(id)].Estado == estadoEmExecucao {
		return errConflito
	}
	r.mudar(id, estadoEmExecucao)
	return nil
}
func (r *repoMemoria) ConcluirExecucao(_ context.Context, id string, _ Posicoes, m map[string]float64, em time.Time) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.falhaGravar != nil {
		return 0, r.falhaGravar
	}
	r.seq++
	r.mudar(id, estadoConcluido)
	r.cenarios[r.indice(id)].Resultado = &Resultado{ResultadoID: r.seq, Metricas: m, ConcluidoEm: em}
	return r.seq, nil
}
func (r *repoMemoria) FalharExecucao(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mudar(id, estadoFalhado)
	return nil
}
func (r *repoMemoria) FalharInterrompidas(context.Context) (int64, error) { return 0, nil }

func novosComandos() (*Comandos, *repoMemoria, *publicadorFalso) {
	repo, pub := &repoMemoria{refs: map[string]Referencia{}}, &publicadorFalso{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rel := relogio.NovoFalso(t0)
	return &Comandos{servico: context.Background(), repo: repo, rel: rel, log: log,
		executor: NovoExecutor(repo, produtorRestrito{pub}, rel, log, metricas.Novo()),
		fotografar: func(context.Context) (Fotografia, Posicoes, error) {
			return fotoGrande(), Posicoes{"estado": {0: 7, 1: -1}}, nil
		}}, repo, pub
}

// chamar corre um comando, exige o código e devolve os dados.
func chamar(t *testing.T, c *Comandos, comando string, params any, codigo mensagens.CodigoResposta) map[string]any {
	t.Helper()
	b, _ := json.Marshal(params)
	r := c.tratadores()["simulacao."+comando](context.Background(), mensagens.ComandoGestor{Comando: "simulacao." + comando, Utilizador: "ana", Parametros: b})
	if r.Codigo != codigo {
		t.Fatalf("%s %s: código %s (%s), esperado %s", comando, b, r.Codigo, r.Erro, codigo)
	}
	var d map[string]any
	if len(r.Dados) > 0 {
		if err := json.Unmarshal(r.Dados, &d); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

type m map[string]any

func TestCicloDeUmCenario(t *testing.T) {
	c, repo, pub := novosComandos()
	ref := chamar(t, c, "criar_referencia", m{"nome": "Manhã"}, mensagens.CodigoOK)
	if ref["cais"] != 6.0 || ref["cais_ocupados"] != 2.0 || ref["escalas"] != 60.0 {
		t.Errorf("referência: %v", ref)
	}
	novo := func(nome string, p m) string {
		d := chamar(t, c, "criar_cenario", m{"nome": nome, "referencia_id": ref["referencia_id"], "semente": 42, "parametros": p}, mensagens.CodigoOK)
		if d["estado"] != estadoCriado || d["versao"] != 1.0 || d["criado_por"] != "ana" {
			t.Errorf("cenário: %v", d)
		}
		return d["cenario_id"].(string)
	}
	neutro, cheio := novo("Normal", m{}), novo("Cheio", m{"multiplicador_chegadas": 3, "espacos_fechados": []string{"CAIS01"}})
	chamar(t, c, "comparar", m{"cenario_a": neutro, "cenario_b": cheio}, mensagens.CodigoConflito) // por executar

	executar := func(id string) map[string]float64 {
		d := chamar(t, c, "executar", m{"cenario_id": id}, mensagens.CodigoOK)
		if d["estado"] != estadoEmExecucao {
			t.Errorf("executar: %v", d)
		}
		c.executor.Esperar()
		cen, _ := repo.ObterCenario(context.Background(), id)
		if cen.Estado != estadoConcluido || cen.Resultado == nil {
			t.Fatalf("cenário por concluir: %+v", cen)
		}
		return cen.Resultado.Metricas
	}
	a := executar(neutro)
	b1 := executar(cheio)
	if b2 := executar(cheio); !reflect.DeepEqual(b1, b2) {
		t.Errorf("duas execuções diferentes (RNF11):\n%v\n%v", b1, b2)
	}

	if len(pub.payloads) != 3 {
		t.Fatalf("publicados %d resultados, esperados 3", len(pub.payloads))
	}
	pn, pc := pub.payloads[0].(mensagens.ResultadoSimulacao), pub.payloads[1].(mensagens.ResultadoSimulacao)
	if pn.Comparacao != nil || pn.Validar() != nil || pn.Semente != 42 {
		t.Errorf("resultado neutro: %+v", pn)
	}
	if want := arredondar2(b1[metServidos] - a[metServidos]); pc.Comparacao[metServidos] != want || want == 0 {
		t.Errorf("comparação publicada: %v, esperado servidos = %v", pc.Comparacao, want)
	}

	d := chamar(t, c, "comparar", m{"cenario_a": neutro, "cenario_b": cheio}, mensagens.CodigoOK)
	s := d["metricas"].(map[string]any)[metServidos].(map[string]any)
	if d["mesma_referencia"] != true || s["a"] != a[metServidos] || s["b"] != b1[metServidos] || s["percentual"] == nil {
		t.Errorf("comparar: %v", d)
	}
	l := chamar(t, c, "listar", m{}, mensagens.CodigoOK)
	if len(l["cenarios"].([]any)) != 2 || len(l["referencias"].([]any)) != 1 {
		t.Errorf("listar: %v", l)
	}
	o := chamar(t, c, "obter", m{"cenario_id": cheio}, mensagens.CodigoOK)
	if o["resultado"].(map[string]any)["comparacao"] == nil {
		t.Errorf("obter sem comparação: %v", o)
	}
}

func TestVersoesDeUmCenario(t *testing.T) {
	c, _, _ := novosComandos()
	ref := chamar(t, c, "criar_referencia", m{"nome": "R"}, mensagens.CodigoOK)["referencia_id"]
	v1 := chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1}, mensagens.CodigoOK)["cenario_id"].(string)
	v2 := chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 2, "cenario_anterior": v1}, mensagens.CodigoOK)
	v3 := chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 3, "cenario_anterior": v1}, mensagens.CodigoOK)
	if v2["cenario_id"] != v1+"-v2" || v2["versao"] != 2.0 || v3["cenario_id"] != v1+"-v3" || v3["versao"] != 3.0 {
		t.Errorf("versões: %v, %v", v2["cenario_id"], v3["cenario_id"])
	}
	if d := chamar(t, c, "obter", m{"cenario_id": v1}, mensagens.CodigoOK); d["semente"] != 1.0 {
		t.Errorf("a versão 1 mudou: %v", d)
	}
}

func TestComandosRecusados(t *testing.T) {
	c, repo, _ := novosComandos()
	ref := chamar(t, c, "criar_referencia", m{"nome": "R"}, mensagens.CodigoOK)["referencia_id"]
	inv, falta := mensagens.CodigoInvalido, mensagens.CodigoNaoEncontrado
	chamar(t, c, "criar_referencia", m{"nome": " "}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "", "referencia_id": ref, "semente": 1}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "X", "semente": 1}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1.5}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1, "parametros": m{"espacos_fechados": []string{"CAIS77"}}}, inv)
	chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": "NADA", "semente": 1}, falta)
	chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1, "cenario_anterior": "NADA"}, falta)
	chamar(t, c, "executar", m{}, inv)
	chamar(t, c, "executar", m{"cenario_id": "NADA"}, falta)
	chamar(t, c, "comparar", m{"cenario_a": "X"}, inv)

	id := chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1}, mensagens.CodigoOK)["cenario_id"].(string)
	repo.mudar(id, estadoEmExecucao)
	chamar(t, c, "executar", m{"cenario_id": id}, mensagens.CodigoConflito)

	c.fotografar = func(context.Context) (Fotografia, Posicoes, error) { return Fotografia{}, nil, errors.New("sem Kafka") }
	chamar(t, c, "criar_referencia", m{"nome": "R"}, mensagens.CodigoErroInterno)
}

func TestFalhaAGravarDeixaOCenarioFalhado(t *testing.T) {
	c, repo, pub := novosComandos()
	ref := chamar(t, c, "criar_referencia", m{"nome": "R"}, mensagens.CodigoOK)["referencia_id"]
	id := chamar(t, c, "criar_cenario", m{"nome": "X", "referencia_id": ref, "semente": 1}, mensagens.CodigoOK)["cenario_id"].(string)
	repo.falhaGravar = errors.New("disco cheio")
	chamar(t, c, "executar", m{"cenario_id": id}, mensagens.CodigoOK)
	c.executor.Esperar()
	if cen, _ := repo.ObterCenario(context.Background(), id); cen.Estado != estadoFalhado || len(pub.payloads) != 0 {
		t.Errorf("estado %s, publicados %d", cen.Estado, len(pub.payloads))
	}
	repo.falhaGravar = nil
	chamar(t, c, "executar", m{"cenario_id": id}, mensagens.CodigoOK) // pode repetir-se
	c.executor.Esperar()
}
