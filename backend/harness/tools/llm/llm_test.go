package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFromEnvKeepsGroqWhenItsKeyIsSet(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("LLM_MODEL", "")
	t.Setenv("LLM_BASE_URL", "")
	t.Setenv("GROQ_MODEL", "")
	t.Setenv("GROQ_BASE_URL", "")
	t.Setenv("GPT_OSS_API_KEY", "groq-key")
	t.Setenv("OPENAI_API_KEY", "openai-key")
	got := FromEnv()
	if got.Name != "groq" || got.Key != "groq-key" || got.Model != "openai/gpt-oss-120b" {
		t.Fatalf("%+v", got)
	}
}

func TestFromEnvSelectsTheOnlyOtherKey(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "")
	t.Setenv("LLM_MODEL", "")
	for _, name := range []string{"GPT_OSS_API_KEY", "GROQ_API_KEY", "OPENAI_API_KEY", "CURSOR_API_KEY", "XAI_API_KEY", "GROK_API_KEY", "MODEL_API_KEY", "MUSE_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(name, "")
	}
	t.Setenv("DEEPSEEK_API_KEY", "ds-key")
	got := FromEnv()
	if got.Name != "deepseek" || got.Key != "ds-key" || !strings.Contains(got.BaseURL, "deepseek.com") {
		t.Fatalf("%+v", got)
	}
}

func TestFromEnvProviderOverride(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "Anthropic")
	t.Setenv("LLM_MODEL", "claude-custom")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant")
	t.Setenv("GPT_OSS_API_KEY", "groq-key")
	got := FromEnv()
	if got.Name != "anthropic" || got.Key != "sk-ant" || got.Model != "claude-custom" || got.Wire != "anthropic" {
		t.Fatalf("%+v", got)
	}
}

func TestCompleteAnthropicAndOpenAIShapes(t *testing.T) {
	var sawKey, sawVersion, sawAuth, sawModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawKey = r.Header.Get("x-api-key")
		sawVersion = r.Header.Get("anthropic-version")
		sawAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "claude-sonnet-4-5") {
			sawModel = "anthropic"
			_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Log ::= Rest"}]}`))
			return
		}
		sawModel = "openai"
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	ant := Settings{Name: "anthropic", Key: "sk-ant", Model: "claude-sonnet-4-5", BaseURL: srv.URL, Wire: "anthropic"}
	got, err := ant.Complete(context.Background(), srv.Client(), "parse")
	if err != nil || got != "Log ::= Rest" || sawKey != "sk-ant" || sawVersion == "" || sawModel != "anthropic" {
		t.Fatalf("anthropic got %q err %v key %q ver %q model %s", got, err, sawKey, sawVersion, sawModel)
	}

	oa := Settings{Name: "openai", Key: "sk-oa", Model: "gpt-4.1-mini", BaseURL: srv.URL, Wire: "openai"}
	got, err = oa.Complete(context.Background(), srv.Client(), "parse")
	if err != nil || got != "ok" || sawAuth != "Bearer sk-oa" || sawModel != "openai" {
		t.Fatalf("openai got %q err %v auth %q model %s", got, err, sawAuth, sawModel)
	}
}
