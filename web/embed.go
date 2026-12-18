// Package web embebe a aplicação do Gestor (HTML, CSS e JavaScript sem passo de compilação) no binário do C0.
package web

import "embed"

// Ficheiros é a raiz da aplicação: index.html, css/ e js/.
//
//go:embed index.html css js
var Ficheiros embed.FS
