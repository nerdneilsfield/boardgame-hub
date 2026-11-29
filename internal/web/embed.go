// Package web embeds the built frontend and serves it with SPA fallback.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed dist
var distFS embed.FS

// notBuiltMessage is served for every page while dist/ holds only the build
// placeholder committed to the repository.
const notBuiltMessage = "boardgame-hub frontend not built; run make build-web or use Vite dev server"

// Handler serves the embedded frontend. When dist/index.html is absent it
// answers every page with a plain-text hint; otherwise it serves real assets
// and falls back to index.html for extension-less SPA routes such as
// /rooms/R-123 so a hard refresh keeps working.
func Handler() http.Handler {
	return handler(distFS)
}

// handler builds the frontend handler around an arbitrary filesystem so the
// behaviour can be exercised with fstest.MapFS in tests.
func handler(fsys fs.FS) http.Handler {
	files, err := fs.Sub(fsys, "dist")
	if err != nil {
		return plainText(http.StatusInternalServerError, "frontend assets unavailable: "+err.Error())
	}
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return plainText(http.StatusOK, notBuiltMessage)
	}

	fileServer := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if isAPIPath(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case name == "index.html":
			// http.serveFile would redirect /index.html to ./ ; serve it directly.
			serveIndex(w, r, index)
		case fileExists(files, name):
			fileServer.ServeHTTP(w, r)
		case path.Ext(name) == "":
			serveIndex(w, r, index)
		default:
			http.NotFound(w, r)
		}
	})
}

// fileExists reports whether name is a regular file. Directory requests are
// left to http.FileServerFS, which serves their index.html or lists them.
func fileExists(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, path.Clean(name))
	return err == nil && !info.IsDir()
}

// serveIndex writes the SPA entry page directly instead of redirecting.
func serveIndex(w http.ResponseWriter, r *http.Request, index []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(index)
}

func isAPIPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/") || p == "/ws" || strings.HasPrefix(p, "/ws/")
}

func plainText(status int, msg string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(msg))
	})
}
