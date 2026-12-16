package agent

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/darkflare/harness/tools/llm"
	"github.com/darkflare/harness/tools/parsergen"
)

const (
	groqURL        = "https://api.groq.com/openai/v1/chat/completions"
	defaultModel   = "openai/gpt-oss-120b"
	acceptPercent  = 90.0
	maxIterations  = 5
	sampleCap      = 100
	maxPromptChars = 12000
)

type Config struct {
	APIKey     string
	Model      string
	PromptsDir string
	BaseURL    string
	Provider   string
	Wire       string
	KeyEnv     string
}

type Result struct {
	Grammar        string   `json:"grammar"`
	Parser         string   `json:"parser"`
	Rounds         int      `json:"rounds"`
	Total          int      `json:"total"`
	Parsed         int      `json:"parsed"`
	Failed         int      `json:"failed"`
	SuccessPercent float64  `json:"success_percent"`
	Accepted       bool     `json:"accepted"`
	Sample         []string `json:"sample"`
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	if cfg.Model == "" {
		cfg.Model = defaultModel
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = groqURL
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 2 * time.Minute}}
}

func (c *Client) GenerateParser(ctx context.Context, appType string, lines []string) (Result, error) {
	if err := c.llm().MissingKey(); err != nil {
		return Result{}, err
	}
	if len(lines) == 0 {
		return Result{}, fmt.Errorf("no log lines to parse")
	}
	picked, rest := splitSample(lines, sampleCap)
	holdout := rest
	if len(holdout) == 0 {
		holdout = picked
	}
	promptLines := fitPrompt(picked)
	grammar, err := c.complete(ctx, c.initialPrompt(appType, promptLines))
	if err != nil {
		return Result{}, err
	}
	dir, err := os.MkdirTemp("", "darkflare-parser-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)

	var result Result
	result.Sample = promptLines
	for round := 1; round <= maxIterations; round++ {
		parserPath, genErr := writeParser(grammar, dir)
		if genErr != nil {
			if round == maxIterations {
				return result, fmt.Errorf("parser generation failed: %w", genErr)
			}
			grammar, err = c.complete(ctx, parserFailurePrompt(grammar, genErr))
			if err != nil {
				return result, err
			}
			continue
		}
		eval, err := evaluateGrammar(grammar, holdout)
		if err != nil {
			if round == maxIterations {
				return result, err
			}
			grammar, err = c.complete(ctx, parserFailurePrompt(grammar, err))
			if err != nil {
				return result, err
			}
			continue
		}
		src, _ := os.ReadFile(parserPath)
		result = Result{
			Grammar:        grammar,
			Parser:         string(src),
			Rounds:         round,
			Total:          eval.total,
			Parsed:         eval.parsed,
			Failed:         eval.failed,
			SuccessPercent: eval.percent,
			Accepted:       eval.percent > acceptPercent,
			Sample:         promptLines,
		}
		if result.Accepted || round == maxIterations {
			return result, nil
		}
		grammar, err = c.complete(ctx, failedLinesPrompt(grammar, fitPrompt(eval.failures)))
		if err != nil {
			return result, err
		}
	}
	return result, fmt.Errorf("parser generation did not finish")
}

type eval struct {
	total, parsed, failed int
	percent               float64
	failures              []string
}

func evaluateGrammar(ebnf string, lines []string) (eval, error) {
	g, err := parsergen.ParseEBNF(ebnf)
	if err != nil {
		return eval{}, err
	}
	out := eval{total: len(lines)}
	if len(lines) == 0 {
		out.percent = 100
		return out, nil
	}
	for _, line := range lines {
		if _, err := parsergen.Match(g, line); err != nil {
			out.failed++
			if len(out.failures) < 100 {
				out.failures = append(out.failures, line)
			}
			continue
		}
		out.parsed++
	}
	out.percent = float64(out.parsed) / float64(out.total) * 100
	return out, nil
}

func writeParser(ebnf, dir string) (string, error) {
	path := filepath.Join(dir, "generated.ebnf")
	if err := os.WriteFile(path, []byte(strings.TrimSpace(ebnf)+"\n"), 0o644); err != nil {
		return "", err
	}
	return parsergen.NewParserGenerator().Generate(ebnf, path)
}

func (c *Client) complete(ctx context.Context, prompt string) (string, error) {
	raw, err := c.completeRaw(ctx, prompt)
	if err != nil {
		return "", err
	}
	return extractGrammar(raw), nil
}

func (c *Client) llm() llm.Settings {
	name := c.cfg.Provider
	if name == "" {
		name = "groq"
	}
	wire := c.cfg.Wire
	if wire == "" {
		wire = "openai"
	}
	keyEnv := c.cfg.KeyEnv
	if keyEnv == "" {
		keyEnv = "GROQ_API_KEY"
	}
	return llm.Settings{
		Name:    name,
		Key:     c.cfg.APIKey,
		KeyEnv:  keyEnv,
		Model:   c.cfg.Model,
		BaseURL: c.cfg.BaseURL,
		Wire:    wire,
	}
}

func (c *Client) completeRaw(ctx context.Context, prompt string) (string, error) {
	return c.llm().Complete(ctx, c.http, prompt)
}

func (c *Client) initialPrompt(appType string, logs []string) string {
	tmpl := c.readPrompt("initial_parser_promt.txt", `You are an expert in linguistics. Generate a deterministic grammar for log parsing.
Here are some sample logs
{{logs..}} from an {{app_type}}.
Generate a grammar to extract this {{ }} metadata from.
Return the grammar in W3C EBNF format.`)
	if i := strings.Index(tmpl, "\n===="); i >= 0 {
		tmpl = tmpl[:i]
	}
	body := strings.ReplaceAll(tmpl, "{{logs..}}", strings.Join(logs, "\n"))
	body = strings.ReplaceAll(body, "{{app_type}}", appType)
	body = strings.ReplaceAll(body, "{{ }}", "ip, method, path, status, size, user_agent")
	return strings.TrimSpace(body) + "\n\n" + syntaxGuide
}

func parserFailurePrompt(grammar string, genErr error) string {
	return fmt.Sprintf("The grammar that you generated failed parser generation with this error:\n%s\n\nGrammar:\n%s\n\nReturn just the grammar in W3C EBNF format.\n%s", genErr.Error(), grammar, syntaxGuide)
}

func failedLinesPrompt(grammar string, logs []string) string {
	return fmt.Sprintf("In the grammar below, some lines failed parsing. Regenerate the grammar.\n\n%s\n\nFailed lines:\n%s\n\nReturn just the grammar in W3C EBNF format.\n%s", grammar, strings.Join(logs, "\n"), syntaxGuide)
}

const syntaxGuide = `Use this W3C EBNF syntax:
- A rule is: Name ::= expression
- The first rule matches one entire log line and must not require a trailing newline.
- Separate sequence items with a space. Alternatives use | and groups use ( ).
- expr? is optional, expr* repeats zero or more, expr+ repeats one or more.
- Square brackets are character classes: [0-9], [a-zA-Z], [^"].
- Any character is ? . ?
Return only the grammar.`

func (c *Client) readPrompt(name, fallback string) string {
	dir := c.cfg.PromptsDir
	if dir == "" {
		dir = "harness/prompts"
	}
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return fallback
	}
	return string(raw)
}

func extractGrammar(reply string) string {
	s := strings.TrimSpace(reply)
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			head := rest[:nl]
			if !strings.Contains(head, "::=") && !strings.Contains(head, "=") {
				rest = rest[nl+1:]
			}
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			rest = rest[:end]
		}
		s = rest
	}
	return strings.TrimSpace(s)
}

func splitSample(lines []string, n int) (picked, rest []string) {
	if n > len(lines) {
		n = len(lines)
	}
	if n >= len(lines) {
		return append([]string{}, lines...), nil
	}
	chosen := map[int]bool{}
	step := float64(len(lines)) / float64(n)
	for i := 0; i < n; i++ {
		idx := int(math.Min(float64(len(lines)-1), float64(i)*step))
		chosen[idx] = true
		picked = append(picked, lines[idx])
	}
	for i, line := range lines {
		if !chosen[i] {
			rest = append(rest, line)
		}
	}
	return picked, rest
}

func fitPrompt(lines []string) []string {
	out := make([]string, 0, len(lines))
	n := 0
	for _, line := range lines {
		add := len(line) + 1
		if len(out) > 0 && n+add > maxPromptChars {
			break
		}
		out = append(out, line)
		n += add
	}
	return out
}
