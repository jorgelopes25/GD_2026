// Package web embebe a aplicação do Gestor (HTML, CSS e JavaScript sem passo de compilação) no binário do C0.
package web

import "embed"

// Ficheiros é a raiz da aplicação: index.html (Gestor), condutor.html (ecrã do condutor), css/ e js/.
//
//go:embed index.html condutor.html favicon.svg css js
var Ficheiros embed.FS
