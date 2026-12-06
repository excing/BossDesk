package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestSPAServingWithWebDir(t *testing.T) {
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>SPA-DIR</html>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(webDir, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "assets", "app.js"), []byte("console.log('bossdesk')"), 0o644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}

	r := chi.NewRouter()
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mountSPA(r, webDir)

	// 1. Root serves index.html with no-store
	reqRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	recRoot := httptest.NewRecorder()
	r.ServeHTTP(recRoot, reqRoot)
	if recRoot.Code != http.StatusOK || recRoot.Body.String() != "<html>SPA-DIR</html>" {
		t.Fatalf("GET / got status=%d body=%q", recRoot.Code, recRoot.Body.String())
	}
	if !strings.Contains(recRoot.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("expected no-store Cache-Control on /, got %q", recRoot.Header().Get("Cache-Control"))
	}

	// 2. Client route fallback returns index.html
	reqRoute := httptest.NewRequest(http.MethodGet, "/app/tasks", nil)
	recRoute := httptest.NewRecorder()
	r.ServeHTTP(recRoute, reqRoute)
	if recRoute.Code != http.StatusOK || recRoute.Body.String() != "<html>SPA-DIR</html>" {
		t.Fatalf("GET /app/tasks got status=%d body=%q", recRoute.Code, recRoute.Body.String())
	}

	// 3. /static/assets/app.js serves static asset
	reqAsset := httptest.NewRequest(http.MethodGet, "/static/assets/app.js", nil)
	recAsset := httptest.NewRecorder()
	r.ServeHTTP(recAsset, reqAsset)
	if recAsset.Code != http.StatusOK || recAsset.Body.String() != "console.log('bossdesk')" {
		t.Fatalf("GET /static/assets/app.js got status=%d body=%q", recAsset.Code, recAsset.Body.String())
	}

	// 4. Reserved API prefix must return JSON 404 instead of index.html
	reqAPI := httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil)
	recAPI := httptest.NewRecorder()
	r.ServeHTTP(recAPI, reqAPI)
	if recAPI.Code != http.StatusNotFound {
		t.Fatalf("GET /api/v1/unknown expected 404, got %d", recAPI.Code)
	}
	var errResp map[string]any
	if err := json.Unmarshal(recAPI.Body.Bytes(), &errResp); err != nil || errResp["ok"] != false {
		t.Fatalf("expected unified JSON error envelope, got %q", recAPI.Body.String())
	}
}

func TestSPAServingEmbeddedFallback(t *testing.T) {
	r := chi.NewRouter()
	mountSPA(r, "")

	req := httptest.NewRequest(http.MethodGet, "/app/agents", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from embedded SPA, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `<div id="root">`) {
		t.Fatalf("expected embedded index.html root mount, got %q", rec.Body.String())
	}
}
