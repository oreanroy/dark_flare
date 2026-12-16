// Package llm calls one chat model. The provider is chosen with LLM_PROVIDER.
// Each provider reads its own API key from the environment.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Settings is one configured chat provider.
type Settings struct {
	Name    string
	Key     string
	KeyEnv  string
	Model   string
	BaseURL string
	// Wire is "openai" or "anthropic".
	Wire string
}

type spec struct {
	name    string
	wire    string
	model   string
	url     string
	keyEnvs []string
}

var catalog = []spec{
	{name: "groq", wire: "openai", model: "openai/gpt-oss-120b", url: "https://api.groq.com/openai/v1/chat/completions", keyEnvs: []string{"GPT_OSS_API_KEY", "GROQ_API_KEY"}},
	{name: "openai", wire: "openai", model: "gpt-4.1-mini", url: "https://api.openai.com/v1/chat/completions", keyEnvs: []string{"OPENAI_API_KEY"}},
	{name: "cursor", wire: "openai", model: "composer-2.5", url: "https://api.cursor.com/v1/chat/completions", keyEnvs: []string{"CURSOR_API_KEY"}},
	{name: "grok", wire: "openai", model: "grok-3", url: "https://api.x.ai/v1/chat/completions", keyEnvs: []string{"XAI_API_KEY", "GROK_API_KEY"}},
	{name: "muse", wire: "openai", model: "muse-spark-1.3", url: "https://api.meta.ai/v1/chat/completions", keyEnvs: []string{"MODEL_API_KEY", "MUSE_API_KEY"}},
	{name: "anthropic", wire: "anthropic", model: "claude-sonnet-4-5", url: "https://api.anthropic.com/v1/messages", keyEnvs: []string{"ANTHROPIC_API_KEY"}},
	{name: "deepseek", wire: "openai", model: "deepseek-chat", url: "https://api.deepseek.com/chat/completions", keyEnvs: []string{"DEEPSEEK_API_KEY"}},
	{name: "openrouter", wire: "openai", model: "openai/gpt-4.1-mini", url: "https://openrouter.ai/api/v1/chat/completions", keyEnvs: []string{"OPENROUTER_API_KEY"}},
}

// FromEnv selects a provider. LLM_PROVIDER picks the name. When it is empty
// and a Groq key is set, Groq stays selected so an existing .env keeps working.
// LLM_MODEL overrides the provider's default model. LLM_BASE_URL overrides the endpoint.
func FromEnv() Settings {
	name := strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROVIDER")))
	if name == "" {
		groq, _ := find("groq")
		if keyOf(groq) != "" {
			name = "groq"
		} else {
			for _, item := range catalog {
				if keyOf(item) != "" {
					name = item.name
					break
				}
			}
		}
	}
	if name == "" {
		name = "groq"
	}
	item, ok := find(name)
	if !ok {
		return Settings{Name: name, KeyEnv: "unknown", Wire: "openai"}
	}
	model := strings.TrimSpace(os.Getenv("LLM_MODEL"))
	if model == "" && item.name == "groq" {
		model = strings.TrimSpace(os.Getenv("GROQ_MODEL"))
	}
	if model == "" {
		model = item.model
	}
	base := strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	if base == "" && item.name == "groq" {
		base = strings.TrimSpace(os.Getenv("GROQ_BASE_URL"))
	}
	if base == "" {
		base = item.url
	}
	key, keyEnv := keyOf(item), item.keyEnvs[0]
	for _, envName := range item.keyEnvs {
		if strings.TrimSpace(os.Getenv(envName)) != "" {
			keyEnv = envName
			break
		}
	}
	return Settings{
		Name:    item.name,
		Key:     key,
		KeyEnv:  keyEnv,
		Model:   model,
		BaseURL: base,
		Wire:    item.wire,
	}
}

// MissingKey reports that the selected provider has no token.
func (s Settings) MissingKey() error {
	if s.KeyEnv == "unknown" {
		return fmt.Errorf("unknown LLM provider %q", s.Name)
	}
	if s.Key != "" {
		return nil
	}
	if item, ok := find(s.Name); ok {
		return fmt.Errorf("%s is not set", strings.Join(item.keyEnvs, " or "))
	}
	envName := s.KeyEnv
	if envName == "" {
		envName = "API key"
	}
	return fmt.Errorf("%s is not set", envName)
}

// Complete sends one user prompt and returns the assistant text.
func (s Settings) Complete(ctx context.Context, client *http.Client, prompt string) (string, error) {
	if err := s.MissingKey(); err != nil {
		return "", err
	}
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	body, err := s.requestBody(prompt)
	if err != nil {
		return "", err
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.BaseURL, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		s.setHeaders(req)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return "", err
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			lastErr = fmt.Errorf("%s %s", s.Name, resp.Status)
			wait := retryWait(string(raw))
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return "", ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("%s %s: %s", s.Name, resp.Status, truncate(string(raw), 400))
		}
		text, err := s.readReply(raw)
		if err != nil {
			return "", err
		}
		return text, nil
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("%s request failed", s.Name)
}

func (s Settings) requestBody(prompt string) ([]byte, error) {
	if s.Wire == "anthropic" {
		return json.Marshal(map[string]any{
			"model":      s.Model,
			"max_tokens": 8192,
			"messages": []map[string]string{{
				"role":    "user",
				"content": prompt,
			}},
		})
	}
	return json.Marshal(map[string]any{
		"model": s.Model,
		"messages": []map[string]string{{
			"role":    "user",
			"content": prompt,
		}},
	})
}

func (s Settings) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	if s.Wire == "anthropic" {
		req.Header.Set("x-api-key", s.Key)
		req.Header.Set("anthropic-version", "2023-06-01")
		return
	}
	req.Header.Set("Authorization", "Bearer "+s.Key)
	if s.Name == "openrouter" {
		req.Header.Set("HTTP-Referer", "https://github.com/oreanroy/dark_flare")
		req.Header.Set("X-Title", "Dark Flare")
	}
}

func (s Settings) readReply(raw []byte) (string, error) {
	if s.Wire == "anthropic" {
		var parsed struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return "", err
		}
		var b strings.Builder
		for _, part := range parsed.Content {
			b.WriteString(part.Text)
		}
		if strings.TrimSpace(b.String()) == "" {
			return "", fmt.Errorf("%s returned no message", s.Name)
		}
		return b.String(), nil
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("%s returned no message", s.Name)
	}
	return parsed.Choices[0].Message.Content, nil
}

func find(name string) (spec, bool) {
	for _, item := range catalog {
		if item.name == name {
			return item, true
		}
	}
	return spec{}, false
}

func keyOf(item spec) string {
	for _, envName := range item.keyEnvs {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v
		}
	}
	return ""
}

func retryWait(body string) time.Duration {
	const prefix = "Please try again in "
	i := strings.Index(body, prefix)
	if i < 0 {
		return 5 * time.Second
	}
	rest := body[i+len(prefix):]
	end := strings.Index(rest, "s")
	if end < 0 {
		return 5 * time.Second
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(rest[:end]), 64)
	if err != nil || secs <= 0 {
		return 5 * time.Second
	}
	return time.Duration((secs+1)*1000) * time.Millisecond
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
