package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/secret"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

func withBox(t *testing.T, st *store.Store) {
	t.Helper()
	box, err := secret.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBox(box); err != nil {
		t.Fatal(err)
	}
}

func TestCreateApplicationAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	withBox(t, st)
	srv := New(st, config.Config{})
	body := `{
		"name":"edge-nginx",
		"type":"web_server",
		"subtype":"nginx",
		"connector":{
			"type":"kafka",
			"username":"user",
			"password":"pw",
			"api_key":"key",
			"brokers":["kafka:9092"],
			"topic":"logs"
		}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/applications", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data store.Application `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Data.Name != "edge-nginx" || out.Data.Subtype != "nginx" || out.Data.Connector == nil {
		t.Fatalf("%+v", out.Data)
	}
	if out.Data.Connector.Type != "kafka" || out.Data.Connector.Password != "" {
		t.Fatalf("%+v", out.Data.Connector)
	}
	if string(out.Data.Connector.Config) == "{}" || !bytes.Contains(out.Data.Connector.Config, []byte("topic")) {
		t.Fatalf("config=%s", out.Data.Connector.Config)
	}
}

func TestManageApplicationAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	withBox(t, st)
	srv := New(st, config.Config{})

	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "app.log")
	if err := os.WriteFile(logPath, []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DARKFLARE_LOG_ROOT", logDir)
	created := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge","type":"web_server","subtype":"nginx",
		"connector":{"type":"file","log_source":"`+logPath+`","password":"secret","api_key":"key","path":"`+logPath+`"}
	}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", created.Code, created.Body.String())
	}
	var createdBody struct {
		Data store.Application `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatal(err)
	}
	id := createdBody.Data.ID

	updated := putJSON(t, srv, "/api/v1/applications/"+id+"/connector", `{
		"type":"file","log_source":"`+logPath+`","username":"ops","path":"`+logPath+`"
	}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", updated.Code, updated.Body.String())
	}
	var updatedBody struct {
		Data store.Application `json:"data"`
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &updatedBody); err != nil {
		t.Fatal(err)
	}
	if updatedBody.Data.Connector == nil || updatedBody.Data.Connector.Type != "file" || updatedBody.Data.Connector.UserName != "ops" {
		t.Fatalf("%+v", updatedBody.Data.Connector)
	}
	if updatedBody.Data.Connector.Password != "" || !updatedBody.Data.Connector.HasPassword {
		t.Fatalf("secret leaked or dropped: %+v", updatedBody.Data.Connector)
	}
	secret, err := st.GetConnector(updatedBody.Data.ConnectorID)
	if err != nil {
		t.Fatal(err)
	}
	if secret.Password != "secret" || secret.APIKey != "key" {
		t.Fatalf("stored secrets: %+v", secret)
	}

	sampled := postJSON(t, srv, "/api/v1/applications/"+id+"/samples", `{"from":"now","limit":10}`)
	if sampled.Code != http.StatusOK {
		t.Fatalf("sample status=%d body=%s", sampled.Code, sampled.Body.String())
	}
	var sampleBody struct {
		Data struct {
			Lines     []string `json:"lines"`
			LineCount int      `json:"line_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sampled.Body.Bytes(), &sampleBody); err != nil {
		t.Fatal(err)
	}
	if sampleBody.Data.LineCount != 2 || sampleBody.Data.Lines[0] != "alpha" {
		t.Fatalf("%+v", sampleBody.Data)
	}

	got := httptest.NewRecorder()
	srv.Handler().ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/samples", nil))
	if got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte("beta")) {
		t.Fatalf("get samples status=%d body=%s", got.Code, got.Body.String())
	}

	reset := httptest.NewRecorder()
	srv.Handler().ServeHTTP(reset, httptest.NewRequest(http.MethodDelete, "/api/v1/applications/"+id+"/samples", nil))
	if reset.Code != http.StatusOK {
		t.Fatalf("reset status=%d body=%s", reset.Code, reset.Body.String())
	}
	empty, err := st.GetSample(id)
	if err != nil {
		t.Fatal(err)
	}
	if empty.LineCount != 0 {
		t.Fatalf("%+v", empty)
	}

	missing := putJSON(t, srv, "/api/v1/applications/missing/connector", `{"type":"file","path":"/tmp/x"}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status=%d body=%s", missing.Code, missing.Body.String())
	}

	regen := postJSON(t, srv, "/api/v1/applications/"+id+"/parser", `{"from":"now","limit":10}`)
	if regen.Code != http.StatusBadGateway {
		t.Fatalf("parser status=%d body=%s", regen.Code, regen.Body.String())
	}
	if !bytes.Contains(regen.Body.Bytes(), []byte("GROQ_API_KEY")) {
		t.Fatalf("body=%s", regen.Body.String())
	}

	listed := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/api/v1/applications", nil))
	if listed.Code != http.StatusOK || !bytes.Contains(listed.Body.Bytes(), []byte(id)) {
		t.Fatalf("list status=%d body=%s", listed.Code, listed.Body.String())
	}

	second := postJSON(t, srv, "/api/v1/applications", `{"name":"edge-2","type":"web_server","subtype":"nginx","connector":{"type":"file","path":"`+logPath+`"}}`)
	if second.Code != http.StatusCreated {
		t.Fatalf("second create status=%d body=%s", second.Code, second.Body.String())
	}
}

func postJSON(t *testing.T, srv *Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func putJSON(t *testing.T, srv *Server, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}
