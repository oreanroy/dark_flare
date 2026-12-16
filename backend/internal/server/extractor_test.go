package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/store"
	"github.com/gin-gonic/gin"
)

const extractorTestEBNF = `
line = ip, " ", ident, " ", user, " [", timestamp, "] ", request, " ", status, " ", bytes, " ", referer, " ", user_agent ;

ip = (digit | "."), { digit | "." } ;
ident = token ;
user = token ;
token = (char - " "), { char - " " } ;
timestamp = { char - "]" } ;
request = '"', { char - '"' }, '"' ;
status = digit, digit, digit ;
bytes = "-" | (digit, { digit }) ;
referer = '"', { char - '"' }, '"' ;
user_agent = '"', { char - '"' }, '"' ;
digit = "0"..."9" ;
char = ? . ? ;
`

const extractorTestLine = `83.149.9.216 - - [17/May/2015:10:05:03 +0000] "GET /presentations/logstash-monitorama-2013/images/kibana-search.png HTTP/1.1" 200 203023 "http://semicomplete.com/" "Mozilla/5.0"`

func TestGenerateAndSaveExtractorAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	st, err := store.Open(t.TempDir() + "/darkflare.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	srv := New(st, config.Config{})

	created := postJSON(t, srv, "/api/v1/applications", `{"name":"edge","type":"web_server","subtype":"nginx"}`)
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

	if _, _, _, err := st.SaveParserArtifacts(id, extractorTestEBNF, "package generated\n", 100, []string{extractorTestLine}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveMetadataSchema(id, "web_server/nginx", []string{"client_ip", "status_code", "user_agent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSample(id, []string{extractorTestLine, extractorTestLine}); err != nil {
		t.Fatal(err)
	}

	missing := httptest.NewRecorder()
	srv.Handler().ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/extractor", nil))
	if missing.Code != http.StatusOK {
		t.Fatalf("get empty=%d body=%s", missing.Code, missing.Body.String())
	}

	gen := postJSON(t, srv, "/api/v1/applications/"+id+"/extractor", `{}`)
	if gen.Code != http.StatusOK {
		t.Fatalf("generate=%d body=%s", gen.Code, gen.Body.String())
	}
	var genBody struct {
		Data struct {
			Saved        bool `json:"saved"`
			ExtractorRun struct {
				Source         string            `json:"source"`
				Accepted       bool              `json:"accepted"`
				SuccessPercent float64           `json:"success_percent"`
				Mapping        map[string]string `json:"mapping"`
			} `json:"extractor_run"`
			Extractor store.Extractor `json:"extractor"`
			Records   []struct {
				Line     string            `json:"line"`
				Metadata map[string]string `json:"metadata"`
			} `json:"records"`
		} `json:"data"`
	}
	if err := json.Unmarshal(gen.Body.Bytes(), &genBody); err != nil {
		t.Fatal(err)
	}
	if !genBody.Data.Saved || !genBody.Data.ExtractorRun.Accepted || genBody.Data.ExtractorRun.Source != "generator" {
		t.Fatalf("%+v", genBody.Data)
	}
	if genBody.Data.Extractor.Mapping["client_ip"] != "ip" {
		t.Fatalf("mapping=%v", genBody.Data.Extractor.Mapping)
	}
	if len(genBody.Data.Records) == 0 || genBody.Data.Records[0].Metadata["client_ip"] != "83.149.9.216" {
		t.Fatalf("records=%+v", genBody.Data.Records)
	}

	preview := httptest.NewRecorder()
	srv.Handler().ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/extractor/preview", nil))
	if preview.Code != http.StatusOK || !bytes.Contains(preview.Body.Bytes(), []byte("83.149.9.216")) {
		t.Fatalf("preview=%d body=%s", preview.Code, preview.Body.String())
	}

	saved := putJSON(t, srv, "/api/v1/applications/"+id+"/extractor", `{"mapping":{"client_ip":"ip","endpoint":"request"}}`)
	if saved.Code != http.StatusOK {
		t.Fatalf("save=%d body=%s", saved.Code, saved.Body.String())
	}
	got := httptest.NewRecorder()
	srv.Handler().ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/api/v1/applications/"+id+"/extractor", nil))
	if got.Code != http.StatusOK {
		t.Fatalf("get=%d body=%s", got.Code, got.Body.String())
	}
	if !bytes.Contains(got.Body.Bytes(), []byte(`"endpoint"`)) {
		t.Fatalf("get body=%s", got.Body.String())
	}
}
