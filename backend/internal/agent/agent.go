package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	if c.cfg.APIKey == "" {
		return Result{}, fmt.Errorf("GROQ_API_KEY is not set")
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

func (c *Client) completeRaw(ctx context.Context, prompt string) (string, error) {
	model := c.cfg.Model
	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{{
			"role":    "user",
			"content": prompt,
		}},
	})
	if err != nil {
		return "", err
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		resp, err := c.http.Do(req)
		if err != nil {
			return "", err
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return "", err
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			lastErr = fmt.Errorf("groq %s", resp.Status)
			wait := groqRetryWait(string(raw))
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
			msg := string(raw)
			if len(msg) > 400 {
				msg = msg[:400]
			}
			return "", fmt.Errorf("groq %s: %s", resp.Status, msg)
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
		if len(parsed.Choices) == 0 {
			return "", fmt.Errorf("groq returned no message")
		}
		return parsed.Choices[0].Message.Content, nil
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fmt.Errorf("groq request failed")
}

func groqRetryWait(body string) time.Duration {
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
