package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSampleCapsAtOneHundred(t *testing.T) {
	lines := make([]string, 250)
	for i := range lines {
		lines[i] = string(rune('a' + i%26))
	}
	picked, rest := sample(lines)
	if len(picked) != 100 || len(rest) != 150 {
		t.Fatalf("picked=%d rest=%d", len(picked), len(rest))
	}
	short, leftover := sample(lines[:40])
	if len(short) != 40 || len(leftover) != 0 {
		t.Fatalf("short=%d leftover=%d", len(short), len(leftover))
	}
}

func TestGroqRetryWaitParsesSeconds(t *testing.T) {
	got := groqRetryWait(`Please try again in 4.7925s. Need more tokens`)
	if got < 5*time.Second || got > 7*time.Second {
		t.Fatalf("%v", got)
	}
}

func TestFitPromptCapsCharacters(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = strings.Repeat("x", 300)
	}
	got := fitPrompt(lines)
	if len(got) == 0 || len(got) >= 100 {
		t.Fatalf("len=%d", len(got))
	}
	n := 0
	for _, line := range got {
		n += len(line) + 1
	}
	if n > maxPromptChars+300 {
		t.Fatalf("chars=%d", n)
	}
}

func TestEvaluateGrammarScoresHoldout(t *testing.T) {
	ebnf := "Line ::= [a-c] \" \" [0-9]\n"
	eval, err := evaluateGrammar(ebnf, []string{"a 1", "b 2", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	if eval.Parsed != 2 || eval.Failed != 1 || eval.Percent < 66 || eval.Percent > 67 {
		t.Fatalf("%+v", eval)
	}
}

func TestParseRegeneratesThenAccepts(t *testing.T) {
	dir := t.TempDir()
	promptRoot = dir
	t.Cleanup(func() { promptRoot = "" })
	if err := os.WriteFile(filepath.Join(dir, "initial_parser_promt.txt"), []byte("logs {{logs..}} from {{app_type}} metadata {{ }}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "iterative_parser_prompt.txt"), []byte("failed_parsing = grammar {{grammar}}\nFailed_parser_generatoin = grammar {{grammar}} error {{error}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	good := "Line ::= [a-z] \" \" [0-9]\n"
	llm := &scripted{replies: []string{"this is not a grammar", good}}
	out := filepath.Join(dir, "out")
	result, err := parse(context.Background(), llm, parseInput{
		LogText:  "a 1\nb 2\nc 3\nd 4\ne 5\nf 6\ng 7\nh 8\ni 9\nj 1\n",
		AppType:  "web_server",
		Metadata: "letter, digit",
		OutDir:   out,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Accepted || result.SuccessPercent <= 90 {
		t.Fatalf("%+v", result)
	}
	if len(llm.prompts) < 2 || !strings.Contains(llm.prompts[1], "error") {
		t.Fatalf("prompts=%d", len(llm.prompts))
	}
}

type scripted struct {
	prompts []string
	replies []string
}

func (s *scripted) Complete(ctx context.Context, prompt string) (string, error) {
	s.prompts = append(s.prompts, prompt)
	if len(s.replies) == 0 {
		return "", os.ErrClosed
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

func TestExtractGrammarStripsFence(t *testing.T) {
	reply := "```ebnf\nLog ::= IP\nIP ::= Digit+\n```"
	got := extractGrammar(reply)
	if strings.Contains(got, "```") || !strings.HasPrefix(got, "Log ::=") {
		t.Fatalf("%q", got)
	}
}

func TestApplyEnvFileReadsQuotedKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte("GPT_OSS_API_KEY=\"test-key\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GPT_OSS_API_KEY", "")
	applyEnvFile(path)
	if got := os.Getenv("GPT_OSS_API_KEY"); got != "test-key" {
		t.Fatalf("GPT_OSS_API_KEY=%q", got)
	}
}

func TestRunLogWritesSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	l := &runLog{path: path, w: f}
	l.Printf("hello %s", "run")
	l.Section("prompt", "sample logs")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if !strings.Contains(got, "hello run") || !strings.Contains(got, "--- prompt ---") || !strings.Contains(got, "sample logs") {
		t.Fatalf("%s", got)
	}
}

func TestPickSpreadsLines(t *testing.T) {
	lines := []string{"a", "b", "c", "d"}
	got := pick(lines, 2)
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("%v", got)
	}
}
