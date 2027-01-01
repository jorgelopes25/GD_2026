package web

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"
)

// As páginas e os módulos só se referem a ficheiros que existem no embed (um erro de nome partiria a aplicação
// sem nenhum teste Go a notar).
func TestReferenciasResolvem(t *testing.T) {
	refHTML := regexp.MustCompile(`(?:src|href)="([^"#?:]+)"`)
	importJS := regexp.MustCompile(`(?m)^\s*(?:import|export)\s[^;]*?from\s+"([^"]+)"`)
	importSolto := regexp.MustCompile(`(?m)^\s*import\s+"([^"]+)"`)
	visitados := 0
	fs.WalkDir(Ficheiros, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(Ficheiros, p)
		var refs []string
		switch path.Ext(p) {
		case ".html":
			for _, m := range refHTML.FindAllStringSubmatch(string(b), -1) {
				refs = append(refs, m[1])
			}
		case ".js":
			for _, m := range importJS.FindAllStringSubmatch(string(b), -1) {
				refs = append(refs, m[1])
			}
			for _, m := range importSolto.FindAllStringSubmatch(string(b), -1) {
				refs = append(refs, m[1])
			}
		default:
			return nil
		}
		visitados++
		for _, r := range refs {
			alvo := path.Clean(path.Join(path.Dir(p), r))
			if _, err := fs.Stat(Ficheiros, alvo); err != nil {
				t.Errorf("%s refere %q, que não existe (%s)", p, r, alvo)
			}
		}
		return nil
	})
	if visitados < 10 {
		t.Fatalf("só %d ficheiros HTML/JS visitados: o embed está incompleto?", visitados)
	}
}

// A CSP do C0 é default-src 'self': nada inline (script, style, atributos style/on*) e nada de fora.
func TestCompativelComACSP(t *testing.T) {
	proibidos := []*regexp.Regexp{
		regexp.MustCompile(`<script(?:\s[^>]*)?>\s*[^<\s]`),                 // script inline
		regexp.MustCompile(`<style`),                                        // folha inline
		regexp.MustCompile(`\sstyle="`),                                     // atributo style
		regexp.MustCompile(`\son[a-z]+="`),                                  // handler inline
		regexp.MustCompile(`(?:src|href)="(?:https?:)?//`),                  // recurso externo
		regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|eval\(`), // HTML a partir de texto
		regexp.MustCompile(`setAttribute\("style"|\{\s*style:`),             // style posto como atributo pelo JS
	}
	fs.WalkDir(Ficheiros, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".js")) {
			return err
		}
		b, _ := fs.ReadFile(Ficheiros, p)
		for _, re := range proibidos {
			if loc := re.FindIndex(b); loc != nil {
				t.Errorf("%s: %q não passa na CSP (ou injeta HTML)", p, b[loc[0]:loc[1]])
			}
		}
		return nil
	})
}
