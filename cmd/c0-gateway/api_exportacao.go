package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/grupo4/pentagono-twinpark/internal/acessobd"
	"github.com/grupo4/pentagono-twinpark/internal/mensagens"
)

// comPrazoLongo devolve uma cópia das dependências com o prazo de TIMEOUT_EXPORTACAO: criar um ficheiro (T34) ou
// fotografar o terminal a partir dos tópicos (T35) demora mais do que um comando normal.
func (d *Dependencias) comPrazoLongo() *Dependencias {
	c := *d
	if d.TimeoutExportacao > 0 {
		c.TimeoutComando = d.TimeoutExportacao
	}
	return &c
}

// ficheiroExportacao: GET /api/exportacoes/{id}/ficheiro entrega o ficheiro que o C6 deixou no volume partilhado.
// A descarga é registada antes de sair o primeiro byte: sem auditoria, não há ficheiro.
func (d *Dependencias) ficheiroExportacao(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !mensagens.IDValido(id) { // também impede caminhos como ../
		escreverErro(w, http.StatusBadRequest, string(mensagens.CodigoInvalido), "identificador de exportação inválido")
		return
	}
	f, err := abrirExportacao(d.DirExportacoes, id)
	if errors.Is(err, fs.ErrNotExist) {
		escreverErro(w, http.StatusNotFound, string(mensagens.CodigoNaoEncontrado), "a exportação não existe ou já passou o prazo de conservação")
		return
	}
	if err != nil {
		d.Log.Error("abrir exportação", "exportacao_id", id, "erro", err)
		escreverErro(w, http.StatusInternalServerError, string(mensagens.CodigoErroInterno), "erro interno")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		d.Log.Error("ler exportação", "exportacao_id", id, "erro", err)
		escreverErro(w, http.StatusInternalServerError, string(mensagens.CodigoErroInterno), "erro interno")
		return
	}

	resp, ok := d.enviarComando(w, r, "exportacao.registar_descarga", map[string]string{"exportacao_id": id})
	if !ok {
		return
	}
	var reg acessobd.ExportacaoRegistada
	json.Unmarshal(resp.Dados, &reg) // só serve para o nome do ficheiro
	ext := filepath.Ext(info.Name())
	nome := "twinpark-" + id + ext
	if reg.Tipo != "" {
		nome = "twinpark-" + strings.ToLower(reg.Tipo) + "-" + id + ext
	}
	tipo := "text/csv; charset=utf-8"
	if ext == ".json" {
		tipo = "application/json; charset=utf-8"
	}
	w.Header().Set("Content-Type", tipo)
	w.Header().Set("Content-Disposition", `attachment; filename="`+nome+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

func abrirExportacao(dir, id string) (*os.File, error) {
	for _, ext := range []string{".csv", ".json"} {
		f, err := os.Open(filepath.Join(dir, id+ext))
		if !errors.Is(err, fs.ErrNotExist) {
			return f, err
		}
	}
	return nil, fs.ErrNotExist
}

// enviarComando envia um comando e devolve a resposta com sucesso. Em caso de falha já escreveu o erro.
func (d *Dependencias) enviarComando(w http.ResponseWriter, r *http.Request, nome string, params any) (mensagens.RespostaGestor, bool) {
	ctx, cancelar := context.WithTimeout(r.Context(), d.TimeoutComando)
	defer cancelar()
	resp, err := d.Comandos.Enviar(ctx, nome, utilizadorDe(r), params)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			d.Log.Warn("comando sem resposta a tempo", "comando", nome)
			escreverErro(w, http.StatusGatewayTimeout, codigoTimeout, "o serviço não respondeu a tempo")
			return resp, false
		}
		d.Log.Error("comando falhou", "comando", nome, "erro", err)
		escreverErro(w, http.StatusInternalServerError, string(mensagens.CodigoErroInterno), "erro interno")
		return resp, false
	}
	if !resp.Sucesso {
		escreverErroDoServico(w, resp)
		return resp, false
	}
	return resp, true
}
