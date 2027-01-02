// Package web holds the built frontend.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// dist always contains .gitkeep, so the Go code also compiles before the first frontend build.
//
//go:embed all:dist
var files embed.FS

// Handler serves the frontend. Paths without a file get index.html, because the
// frontend decides itself which page belongs to a path.
func Handler() http.Handler { return handler(files) }

func handler(files fs.FS) http.Handler {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	static := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasPrefix(name, "assets/") {
			// File names contain a hash of the content, so browsers may keep them.
			if _, err := fs.Stat(dist, name); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			static.ServeHTTP(w, r)
			return
		}
		if info, err := fs.Stat(dist, name); err == nil && !info.IsDir() && name != ".gitkeep" && name != "index.html" {
			static.ServeHTTP(w, r)
			return
		}
		page, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "The frontend is not built. Run `make build`, or open the address of `make dev`.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// After signing out, the back button must not show a page that the browser kept.
		w.Header().Set("Cache-Control", "no-store")
		w.Write(page)
	})
}
