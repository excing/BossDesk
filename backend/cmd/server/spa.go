package main

import (
	"bytes"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
	"bossdesk/internal/webui"
)

func resolveWebFS(webDir string) (fs.FS, error) {
	if trimmed := strings.TrimSpace(webDir); trimmed != "" {
		return os.DirFS(trimmed), nil
	}
	return webui.Static()
}

func mountSPA(r chi.Router, webDir string) {
	staticFS, err := resolveWebFS(webDir)
	if err != nil {
		return
	}

	staticFiles := http.StripPrefix("/static/", http.FileServer(http.FS(staticFS)))
	r.Handle("/static/*", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/static/" || req.URL.Path == "/static/index.html" {
			setNoStore(w)
		}
		staticFiles.ServeHTTP(w, req)
	}))

	r.Get("/*", func(w http.ResponseWriter, req *http.Request) {
		if isReservedBackendPath(req.URL.Path) {
			httpkit.WriteError(w, req, apperr.NotFound("endpoint not found"), true)
			return
		}
		index, readErr := fs.ReadFile(staticFS, "index.html")
		if readErr != nil {
			httpkit.WriteError(w, req, apperr.NotFound("frontend assets not built"), true)
			return
		}
		setNoStore(w)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, req, "index.html", time.Time{}, bytes.NewReader(index))
	})
}

func setNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
}

func isReservedBackendPath(path string) bool {
	prefixes := []string{"/api", "/healthz", "/mcp", "/static"}
	for _, p := range prefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
