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
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

func TestMetadataIdentifyAndSaveAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(filepath.Join(t.TempDir(), "darkflare.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}

	promptDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(promptDir, "dyanmic_metadata_identtify.txt"), []byte("app={{application_type}}\nlogs={{insert_logs}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ip\":\"\",\"method\":\"\",\"endpoint\":\"\",\"status_code\":\"\"}"}}]}`))
	}))
	defer llm.Close()

	srv := New(st, config.Config{
		GroqAPIKey:  "test-key",
		GroqBaseURL: llm.URL,
		PromptsDir:  promptDir,
	})

	logDir := t.TempDir()
	t.Setenv("DARKFLARE_LOG_ROOT", logDir)
	logPath := filepath.Join(logDir, "nginx.log")
	if err := os.WriteFile(logPath, []byte(`93.180.71.3 - - [17/May/2015:08:05:32 +0000] "GET /downloads/product_1 HTTP/1.1" 304 0`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	created := postJSON(t, srv, "/api/v1/applications", `{
		"name":"edge","type":"web_server","subtype":"nginx",
		"connector":{"type":"file","log_source":"`+logPath+`","path":"`+logPath+`"}
	}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create=%d body=%s", created.Code, created.Body.String())
	}
	var createdBody struct {
		Data store.Application `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &createdBody); err != nil {
		t.Fatal(err)
	}
	id := createdBody.Data.ID

	// GET before saving returns an empty schema.
	initial := httptest.NewRecorder()
	srv.Handler().ServeHTTP(initial, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/metadata", nil))
	if initial.Code != http.StatusOK {
		t.Fatalf("initial get=%d body=%s", initial.Code, initial.Body.String())
	}

	// Identify falls back to connector sampling when sample_logs is empty, without auto-saving schema.
	ident := postJSON(t, srv, "/api/v1/applications/"+id+"/metadata/identify", `{}`)
	if ident.Code != http.StatusOK {
		t.Fatalf("identify=%d body=%s", ident.Code, ident.Body.String())
	}
	var identBody struct {
		Data struct {
			Fields          []string `json:"fields"`
			ApplicationType string   `json:"application_type"`
		} `json:"data"`
	}
	if err := json.Unmarshal(ident.Body.Bytes(), &identBody); err != nil {
		t.Fatal(err)
	}
	if len(identBody.Data.Fields) != 4 || identBody.Data.Fields[0] != "ip" || identBody.Data.ApplicationType != "web_server/nginx" {
		t.Fatalf("identify body=%+v", identBody.Data)
	}

	// Confirm identify did not save to metadata_schemas yet.
	stillEmpty, err := st.GetMetadataSchema(id)
	if err != nil {
		t.Fatal(err)
	}
	if stillEmpty.ID != "" || len(stillEmpty.Fields) != 0 {
		t.Fatalf("expected unsaved schema after identify, got %+v", stillEmpty)
	}

	// Empty field list is rejected.
	badSave := putJSON(t, srv, "/api/v1/applications/"+id+"/metadata", `{"fields":["  "]}`)
	if badSave.Code != http.StatusBadRequest {
		t.Fatalf("bad save=%d body=%s", badSave.Code, badSave.Body.String())
	}

	// Save user-edited fields to metadata_schemas.
	saved := putJSON(t, srv, "/api/v1/applications/"+id+"/metadata", `{
		"application_type":"web_server/nginx",
		"fields":["ip","method","endpoint","user_agent","request_hash"]
	}`)
	if saved.Code != http.StatusOK {
		t.Fatalf("save=%d body=%s", saved.Code, saved.Body.String())
	}
	var savedBody struct {
		Data struct {
			MetadataSchema store.MetadataSchema `json:"metadata_schema"`
			Application    store.Application    `json:"application"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &savedBody); err != nil {
		t.Fatal(err)
	}
	if savedBody.Data.MetadataSchema.ID == "" || len(savedBody.Data.MetadataSchema.Fields) != 5 {
		t.Fatalf("saved schema=%+v", savedBody.Data.MetadataSchema)
	}
	if savedBody.Data.Application.MetadataSchemaID != savedBody.Data.MetadataSchema.ID {
		t.Fatalf("app metadata_schema_id=%q want=%q", savedBody.Data.Application.MetadataSchemaID, savedBody.Data.MetadataSchema.ID)
	}

	// GET returns the saved schema.
	got := httptest.NewRecorder()
	srv.Handler().ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/metadata", nil))
	if got.Code != http.StatusOK || !bytes.Contains(got.Body.Bytes(), []byte("request_hash")) {
		t.Fatalf("get=%d body=%s", got.Code, got.Body.String())
	}
}
