package config

import (
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkflare/harness/tools/llm"
)

type Config struct {
	Port               string
	DatabasePath       string
	GroqAPIKey         string
	GroqModel          string
	GroqBaseURL        string
	PromptsDir         string
	RedisURL           string
	ClickHouseDSN      string
	TokenEncryptionKey string
	APIToken           string
	BindAddr           string
	CORSOrigins        string
	LLMProvider        string
	LLMAPIKey          string
	LLMModel           string
	LLMBaseURL         string
	LLMWire            string
	LLMKeyEnv          string
}

func FromEnv() Config {
	loadDotEnv()
	chat := llm.FromEnv()
	prompts := env("HARNESS_PROMPTS", "")
	if prompts == "" {
		prompts = defaultPromptsDir()
	}
	return Config{
		Port:               env("PORT", "8080"),
		DatabasePath:       env("DATABASE_PATH", "./data/darkflare.db"),
		GroqAPIKey:         firstEnv("GPT_OSS_API_KEY", "GROQ_API_KEY"),
		GroqModel:          env("GROQ_MODEL", "openai/gpt-oss-120b"),
		GroqBaseURL:        env("GROQ_BASE_URL", ""),
		PromptsDir:         prompts,
		RedisURL:           env("REDIS_URL", "redis://127.0.0.1:6379"),
		ClickHouseDSN:      env("CLICKHOUSE_DSN", ""),
		TokenEncryptionKey: env("TOKEN_ENCRYPTION_KEY", ""),
		APIToken:           env("API_TOKEN", ""),
		BindAddr:           env("BIND_ADDR", ""),
		CORSOrigins:        env("CORS_ORIGINS", ""),
		LLMProvider:        chat.Name,
		LLMAPIKey:          chat.Key,
		LLMModel:           chat.Model,
		LLMBaseURL:         chat.BaseURL,
		LLMWire:            chat.Wire,
		LLMKeyEnv:          chat.KeyEnv,
	}
}

// ListenAddr is the API bind address. It stays on loopback unless BIND_ADDR is set.
func (c Config) ListenAddr() string {
	if strings.TrimSpace(c.BindAddr) != "" {
		return strings.TrimSpace(c.BindAddr)
	}
	port := c.Port
	if port == "" {
		port = "8080"
	}
	return net.JoinHostPort("127.0.0.1", port)
}

// Loopback reports whether addr accepts connections only on the local machine.
func Loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// AllowedOrigins is the browser origins that may call the API.
func (c Config) AllowedOrigins() map[string]struct{} {
	raw := strings.TrimSpace(c.CORSOrigins)
	if raw == "" {
		raw = "http://localhost:5173,http://127.0.0.1:5173,http://[::1]:5173"
	}
	out := map[string]struct{}{}
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin != "" {
			out[origin] = struct{}{}
		}
	}
	return out
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func firstEnv(names ...string) string {
	for _, name := range names {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v
		}
	}
	return ""
}

func defaultPromptsDir() string {
	wd, _ := os.Getwd()
	candidates := []string{
		filepath.Join(wd, "harness", "prompts"),
		filepath.Join(wd, "backend", "harness", "prompts"),
		"/app/prompts",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "harness/prompts"
}

func loadDotEnv() {
	wd, err := os.Getwd()
	if err != nil {
		return
	}
	dir := wd
	for i := 0; i < 8; i++ {
		applyEnvFile(filepath.Join(dir, ".env"))
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}

func applyEnvFile(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if key == "" || os.Getenv(key) != "" {
			continue
		}
		_ = os.Setenv(key, val)
	}
}
