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

func TestMetadataPromptUsesDynamicTemplateAndStripsExamples(t *testing.T) {
	dir := t.TempDir()
	tmpl := `Identify fields for {{application_type}}.
Logs: {{insert_logs}}
Return JSON.
===========
example prompt that should not appear`
	if err := os.WriteFile(filepath.Join(dir, "dyanmic_metadata_identtify.txt"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	c := New(Config{PromptsDir: dir})
	got := c.metadataPrompt("web_server/nginx", []string{`1.2.3.4 - - "GET /login HTTP/1.1" 200`})
	if !strings.Contains(got, "web_server/nginx") {
		t.Fatalf("missing app type: %q", got)
	}
	if !strings.Contains(got, `GET /login`) {
		t.Fatalf("missing log line: %q", got)
	}
	if strings.Contains(got, "example prompt that should not appear") {
		t.Fatalf("example section leaked into prompt: %q", got)
	}
}

func TestParseMetadataFieldsPreservesOrderAndCaps(t *testing.T) {
	reply := "```json\n" + `{
  "ip": "",
  "timestamp": "",
  "method": "",
  "endpoint": "",
  "status_code": "",
  "user_agent": "",
  "ip": "dup",
  "f7": "",
  "f8": "",
  "f9": "",
  "f10": "",
  "f11": "",
  "f12": "",
  "f13": "",
  "f14": "",
  "f15": "",
  "f16": ""
}` + "\n```"
	got, err := parseMetadataFields(reply)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != maxMetadataFields {
		t.Fatalf("len=%d want=%d (%v)", len(got), maxMetadataFields, got)
	}
	wantPrefix := []string{"ip", "timestamp", "method", "endpoint", "status_code", "user_agent"}
	for i, w := range wantPrefix {
		if got[i] != w {
			t.Fatalf("got[%d]=%q want=%q (all=%v)", i, got[i], w, got)
		}
	}
}

func TestParseMetadataFieldsFallbacks(t *testing.T) {
	fromArray, err := parseMetadataFields(`["Client-IP", "Method", "Status"]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(fromArray) != 3 || fromArray[0] != "client_ip" || fromArray[1] != "method" || fromArray[2] != "status" {
		t.Fatalf("array=%v", fromArray)
	}

	fromPseudoObj, err := parseMetadataFields("{\n ip,\n req_size,\n user_agent..\n}")
	if err != nil {
		t.Fatal(err)
	}
	if len(fromPseudoObj) != 3 || fromPseudoObj[0] != "ip" || fromPseudoObj[2] != "user_agent" {
		t.Fatalf("pseudo=%v", fromPseudoObj)
	}
}

func TestGenerateMetadataFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dyanmic_metadata_identtify.txt"), []byte("app={{application_type}}\nlogs={{insert_logs}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seenPrompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if len(req.Messages) > 0 {
			seenPrompt = req.Messages[0].Content
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ip\":\"\",\"method\":\"\",\"status_code\":\"\"}"}}]}`))
	}))
	defer srv.Close()

	c := New(Config{APIKey: "test-key", BaseURL: srv.URL, PromptsDir: dir})
	fields, err := c.GenerateMetadataFields(context.Background(), "web_server/nginx", []string{
		`93.180.71.3 - - "GET /downloads HTTP/1.1" 304 0`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenPrompt, "web_server/nginx") || !strings.Contains(seenPrompt, "93.180.71.3") {
		t.Fatalf("unexpected prompt: %q", seenPrompt)
	}
	if len(fields) != 3 || fields[0] != "ip" || fields[1] != "method" || fields[2] != "status_code" {
		t.Fatalf("fields=%v", fields)
	}
}
