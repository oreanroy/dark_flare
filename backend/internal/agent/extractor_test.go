package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const extractorEBNF = `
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

const extractorLine = `83.149.9.216 - - [17/May/2015:10:05:03 +0000] "GET /presentations/logstash-monitorama-2013/images/kibana-search.png HTTP/1.1" 200 203023 "http://semicomplete.com/" "Mozilla/5.0"`

func TestGenerateExtractorUsesDeterministicService(t *testing.T) {
	c := New(Config{})
	got, err := c.GenerateExtractor(context.Background(), extractorEBNF, "", []string{"client_ip", "status_code", "user_agent"}, []string{extractorLine, extractorLine})
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "generator" || !got.Accepted {
		t.Fatalf("%+v", got)
	}
	if got.Mapping["client_ip"] != "ip" || got.Extracted != 2 {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got.Code, "func Extract") {
		t.Fatalf("code=%s", got.Code)
	}
}

func TestGenerateExtractorFallsBackToLLM(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "extractor_generator.txt"), []byte("captures={{captures}}\nfields={{metadata_fields}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) > 0 {
			seen = req.Messages[0].Content
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"request_hash\":\"request\",\"client_ip\":\"ip\"}"}}]}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "test-key", BaseURL: srv.URL, PromptsDir: dir})
	got, err := c.GenerateExtractor(context.Background(), extractorEBNF, "", []string{"client_ip", "request_hash"}, []string{extractorLine})
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != "llm" || !got.Accepted {
		t.Fatalf("%+v seen=%q", got, seen)
	}
	if got.Mapping["request_hash"] != "request" || got.Mapping["client_ip"] != "ip" {
		t.Fatalf("%v", got.Mapping)
	}
	if !strings.Contains(seen, "client_ip") || !strings.Contains(seen, "request_hash") {
		t.Fatalf("prompt=%q", seen)
	}
}
