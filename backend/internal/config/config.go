package config

import (
	"os"
	"path/filepath"
	"strings"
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
}

func FromEnv() Config {
	loadDotEnv()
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
	}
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
