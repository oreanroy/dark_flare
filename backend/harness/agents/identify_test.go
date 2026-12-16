package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAppIdentityBraceFormat(t *testing.T) {
	got, err := parseAppIdentity("{application_type:web_server\napplication_sub_type:ngnix}")
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "web_server" || got.SubType != "nginx" {
		t.Fatalf("%+v", got)
	}
}

func TestParseAppIdentityJSON(t *testing.T) {
	got, err := parseAppIdentity(`{"application_type":"api_gateway","application_sub_type":"kong"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "api_gateway" || got.SubType != "kong" {
		t.Fatalf("%+v", got)
	}
}

func TestIdentifyAppTypeUsesPromptAndSample(t *testing.T) {
	dir := t.TempDir()
	promptRoot = dir
	t.Cleanup(func() { promptRoot = "" })
	if err := os.WriteFile(filepath.Join(dir, "identify_application_type.txt"), []byte("look at {{log lines..}}\n{application_type:web_server\napplication_sub_type:apache}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	llm := &scripted{replies: []string{"{application_type:web_server\napplication_sub_type:apache}"}}
	id, err := identifyAppType(context.Background(), llm, []string{
		`127.0.0.1 - - [17/May/2015:08:05:32 +0000] "GET / HTTP/1.1" 200 10`,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if id.Type != "web_server" || id.SubType != "apache" {
		t.Fatalf("%+v", id)
	}
	if len(llm.prompts) != 1 || !strings.Contains(llm.prompts[0], "127.0.0.1") {
		t.Fatalf("prompt=%q", llm.prompts)
	}
}
