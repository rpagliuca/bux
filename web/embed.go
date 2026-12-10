// Package web embute o frontend compilado (npm run build em web/) no binário.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler serve o frontend. index.html nunca fica em cache; os arquivos com hash no nome ficam um ano.
func Handler() http.Handler {
	arquivos, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	if _, err := fs.Stat(arquivos, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "frontend não compilado: rode npm ci && npm run build em web/ e recompile o binário", http.StatusNotFound)
		})
	}
	servidor := http.FileServerFS(arquivos)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		servidor.ServeHTTP(w, r)
	})
}
