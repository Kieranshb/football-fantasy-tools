package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// The dashboard's source is in /web. Building it fills this folder; without
// that, everything but the pages still works.
//
//go:embed all:dist
var dist embed.FS

// Dist is the built dashboard.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // only if the name above is wrong
	}
	return sub
}

// pages serves the built files. The browser handles addresses like /market, so
// those all get index.html.
func pages(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if info, err := fs.Stat(ui, name); err == nil && !info.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // names change with the contents
			}
			files.ServeHTTP(w, r)
			return
		}
		if path.Ext(name) != "" && name != "index.html" {
			http.NotFound(w, r)
			return
		}
		page, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.Error(w, "The dashboard hasn't been built. Run docker compose up --build, or npm run build in web/.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(page)
	})
}
