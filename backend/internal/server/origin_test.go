package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

func TestForeignOriginRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	srv := New(st, config.Config{})

	denied := httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil)
	denied.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, denied)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status=%d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cors header %q", rec.Header().Get("Access-Control-Allow-Origin"))
	}

	allowed := httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil)
	allowed.Header.Set("Origin", "http://localhost:5173")
	ok := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ok, allowed)
	if ok.Code != http.StatusOK {
		t.Fatalf("local origin status=%d body=%s", ok.Code, ok.Body.String())
	}
	if ok.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("cors header %q", ok.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestAPITokenRequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	srv := New(st, config.Config{APIToken: "local-token"})

	missing := httptest.NewRecorder()
	srv.Handler().ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil))
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status=%d", missing.Code)
	}

	authed := httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil)
	authed.Header.Set("Authorization", "Bearer local-token")
	ok := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ok, authed)
	if ok.Code != http.StatusOK {
		t.Fatalf("authed status=%d body=%s", ok.Code, ok.Body.String())
	}
}
