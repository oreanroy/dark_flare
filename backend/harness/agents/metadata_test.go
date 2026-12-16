package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMetadataFieldsObjectExample(t *testing.T) {
	reply := `{
    ip,
    req_size,
    resp_size,
    header,
    end_point,
    user_agent,
    method,
    body_indicators,
    request_hash..
}`
	got, err := parseMetadataFields(reply)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 6 || got[0] != "ip" || !contains(got, "user_agent") {
		t.Fatalf("%v", got)
	}
	if len(got) > maxMetadataFields {
		t.Fatalf("too many: %v", got)
	}
}

func TestParseMetadataFieldsJSON(t *testing.T) {
	got, err := parseMetadataFields(`{"ip":"","method":"GET","status":200}`)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(got, "ip") || !contains(got, "method") || !contains(got, "status") {
		t.Fatalf("%v", got)
	}
}

func TestIdentifyMetadataUsesParsedRecords(t *testing.T) {
	dir := t.TempDir()
	promptRoot = dir
	t.Cleanup(func() { promptRoot = "" })
	if err := os.WriteFile(filepath.Join(dir, "dyanmic_metadata_identtify.txt"), []byte("app {{application_type}}\n{{parsed_logs}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llm := &scripted{replies: []string{`{"ip":"1.2.3.4","method":"GET","path":"/"}`}}
	fields, err := identifyMetadata(context.Background(), llm, "web_server/nginx", []map[string]string{
		{"IP": "1.2.3.4", "Method": "GET", "Path": "/index"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(fields, "ip") || !contains(fields, "method") {
		t.Fatalf("%v", fields)
	}
	if len(llm.prompts) != 1 || !strings.Contains(llm.prompts[0], "1.2.3.4") || !strings.Contains(llm.prompts[0], "web_server/nginx") {
		t.Fatalf("prompt=%q", llm.prompts)
	}
}

func contains(in []string, want string) bool {
	for _, s := range in {
		if s == want {
			return true
		}
	}
	return false
}
