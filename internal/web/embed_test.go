package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandlerNotBuiltShowsPlaceholderHint(t *testing.T) {
	h := handler(fstest.MapFS{
		"dist/placeholder.txt": &fstest.MapFile{Data: []byte("placeholder for go:embed when web frontend is not built\n")},
	})
	for _, target := range []string{"/", "/rooms/R-123", "/assets/app.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
			t.Fatalf("GET %s: Content-Type = %q, want text/plain", target, ct)
		}
		if body := rec.Body.String(); body != notBuiltMessage {
			t.Fatalf("GET %s: body = %q, want %q", target, body, notBuiltMessage)
		}
	}
}

func TestHandlerServesStaticAssets(t *testing.T) {
	h := handler(fstest.MapFS{
		"dist/index.html":     &fstest.MapFile{Data: []byte("<!doctype html><title>hub</title>")},
		"dist/assets/app.js":  &fstest.MapFile{Data: []byte("console.log(1)")},
		"dist/assets/app.css": &fstest.MapFile{Data: []byte("body{}")},
		"dist/logo.svg":       &fstest.MapFile{Data: []byte("<svg/>")},
	})
	cases := []struct {
		target, body, contentType string
	}{
		{"/", "<!doctype html><title>hub</title>", "text/html"},
		{"/index.html", "<!doctype html><title>hub</title>", "text/html"},
		{"/assets/app.js", "console.log(1)", "javascript"},
		{"/assets/app.css", "body{}", "text/css"},
		{"/logo.svg", "<svg/>", "svg"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", tc.target, rec.Code)
		}
		if rec.Body.String() != tc.body {
			t.Fatalf("GET %s: body = %q, want %q", tc.target, rec.Body.String(), tc.body)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.contentType) {
			t.Fatalf("GET %s: Content-Type = %q, want it to contain %q", tc.target, ct, tc.contentType)
		}
	}
}

func TestHandlerSPAFallback(t *testing.T) {
	h := handler(fstest.MapFS{
		"dist/index.html":    &fstest.MapFile{Data: []byte("<!doctype html><title>hub</title>")},
		"dist/assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	})
	for _, target := range []string{"/rooms/R-123", "/replay/R-123", "/lobby"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200 (index.html fallback)", target, rec.Code)
		}
		if rec.Body.String() != "<!doctype html><title>hub</title>" {
			t.Fatalf("GET %s: body = %q, want index.html", target, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s: Content-Type = %q, want text/html", target, ct)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Fatalf("GET %s: unexpected redirect to %q", target, loc)
		}
	}
	// A missing file with an extension is a real 404, not the SPA shell.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/missing.js: status = %d, want 404", rec.Code)
	}
}

func TestHandlerLeavesAPIPathsAlone(t *testing.T) {
	h := handler(fstest.MapFS{
		"dist/index.html": &fstest.MapFile{Data: []byte("<!doctype html>")},
	})
	for _, target := range []string{"/api/rooms", "/api", "/ws"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s: status = %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "doctype") {
			t.Fatalf("GET %s: served SPA shell for an API path", target)
		}
	}
}

func TestHandlerRejectsNonGET(t *testing.T) {
	h := handler(fstest.MapFS{"dist/index.html": &fstest.MapFile{Data: []byte("idx")}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rooms/R-123", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", allow)
	}
}

func TestDefaultHandlerWorksWithPlaceholderOnly(t *testing.T) {
	// The committed repository ships only dist/placeholder.txt, but a local
	// `make build-web` may have synced a real index.html into the embed dir.
	// Either way the default Handler must answer 200 at "/": the built SPA
	// when index.html exists, otherwise the not-built hint.
	if _, err := distFS.ReadFile("dist/placeholder.txt"); err != nil {
		t.Fatalf("embedded dist/placeholder.txt missing: %v", err)
	}
	h := Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("default Handler: status %d, want 200", rec.Code)
	}
	_, indexErr := fs.ReadFile(distFS, "dist/index.html")
	if indexErr == nil {
		if body := rec.Body.String(); !strings.Contains(body, "<html") || strings.Contains(body, notBuiltMessage) {
			t.Fatalf("built frontend: body %q, want real index.html", body)
		}
		return
	}
	if body := rec.Body.String(); body != notBuiltMessage {
		t.Fatalf("default Handler: body %q, want %q", body, notBuiltMessage)
	}
}
