package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grupo4/pentagono-twinpark/internal/gestor"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

const idExportacao = "01MB3D96VDR6F7G3HVWQ2D9ZT8"

func routerExportacao(t *testing.T, f *comandosFalsos) http.Handler {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, idExportacao+".csv"), []byte("evento_id\nE1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := depsTeste(f, nil)
	d.DirExportacoes = dir
	return novoRouter(d)
}

func TestDescarregarExportacaoRegistaEEntrega(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(map[string]string{"exportacao_id": idExportacao, "tipo": "MOVIMENTOS", "formato": "CSV"})}
	w := pedir(t, routerExportacao(t, f), http.MethodGet, "/api/exportacoes/"+idExportacao+"/ficheiro", "")
	if w.Code != http.StatusOK || w.Body.String() != "evento_id\nE1\n" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `attachment; filename="twinpark-movimentos-`+idExportacao+`.csv"` {
		t.Errorf("Content-Disposition = %s", cd)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %s", ct)
	}
	if c := f.ultima(t); c.comando != "exportacao.registar_descarga" || c.params["exportacao_id"] != idExportacao {
		t.Errorf("comando = %+v", c)
	}
}

func TestDescarregarExportacaoIDInvalido(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Ok(nil)}
	h := routerExportacao(t, f)
	for _, id := range []string{"..%2F..%2Fetc%2Fpasswd", "..%2F" + idExportacao, "abc", strings.ToLower(idExportacao), idExportacao + ".csv"} {
		if w := pedir(t, h, http.MethodGet, "/api/exportacoes/"+id+"/ficheiro", ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d; esperado 400", id, w.Code)
		}
	}
	if w := pedir(t, h, http.MethodGet, "/api/exportacoes/"+strings.Repeat("0", 26)+"/ficheiro", ""); w.Code != http.StatusNotFound {
		t.Errorf("exportação que não existe = %d; esperado 404", w.Code)
	}
	if len(f.chamadas) != 0 {
		t.Errorf("não devia ter havido comandos: %+v", f.chamadas)
	}
}

func TestSemAuditoriaNaoHaFicheiro(t *testing.T) {
	f := &comandosFalsos{resposta: gestor.Erro(mensagens.CodigoErroInterno, "erro no acesso a dados")}
	w := pedir(t, routerExportacao(t, f), http.MethodGet, "/api/exportacoes/"+idExportacao+"/ficheiro", "")
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "E1") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
