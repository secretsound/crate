package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/crate-docs/crate/internal/config"
	"github.com/crate-docs/crate/internal/store"
)

func TestBasePath(t *testing.T) {
	st, err := store.Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "bp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.BasePath = "/crate"
	web := fstest.MapFS{
		"index.html":           {Data: []byte("<html><head></head><body></body></html>")},
		"assets/app-1.js":      {Data: []byte("console.log(1)")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Crate"}`)},
	}
	s := New(Deps{Config: cfg, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Version: "t", Web: web})
	h := s.Handler()

	tests := []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/healthz", 200, `"ok"`},
		{"/crate/healthz", 200, `"ok"`},
		{"/crate/api/v1/setup/status", 200, `"needsSetup":true`},
		{"/crate/some/page", 200, `window.__CRATE_BASE_PATH__="/crate"`},
		{"/crate/some/page", 200, `<head><base href="/crate/">`},
		{"/crate/assets/app-1.js", 200, "console.log(1)"},
		{"/crate/manifest.webmanifest", 200, `"Crate"`},
		{"/crate/assets/missing.js", 404, ""},
		{"/", 302, ""},
		{"/api/v1/setup/status", 404, ""},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("body = %q", rec.Body.String())
			}
		})
	}

	// Session cookies are scoped to the base path.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/crate/api/v1/setup",
		strings.NewReader(`{"username":"admin","password":"supersecret"}`))
	h.ServeHTTP(rec, req)
	if rec.Code != 201 || !strings.Contains(rec.Header().Get("Set-Cookie"), "Path=/crate/") {
		t.Fatalf("setup: %d %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
}
