package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/darkflare/backend/internal/extractorgen"
	tool "github.com/darkflare/harness/tools/extractorgen"
	"github.com/darkflare/harness/tools/parsergen"
)

const extractorRetries = 5

type ExtractorResult struct {
	Mapping        map[string]string `json:"mapping"`
	Code           string            `json:"code"`
	Source         string            `json:"source"`
	Rounds         int               `json:"rounds"`
	Total          int               `json:"total"`
	Parsed         int               `json:"parsed"`
	Extracted      int               `json:"extracted"`
	Failed         int               `json:"failed"`
	SuccessPercent float64           `json:"success_percent"`
	Accepted       bool              `json:"accepted"`
	Unmapped       []string          `json:"unmapped,omitempty"`
	Failures       []string          `json:"failures,omitempty"`
}

func (c *Client) GenerateExtractor(ctx context.Context, grammar, parser string, fields, lines []string) (ExtractorResult, error) {
	if len(fields) == 0 {
		return ExtractorResult{}, fmt.Errorf("metadata fields are required")
	}
	if len(lines) == 0 {
		return ExtractorResult{}, fmt.Errorf("no log lines to test the extractor")
	}
	captures := tool.Captures(parser, grammar)
	if len(captures) == 0 {
		return ExtractorResult{}, fmt.Errorf("parser has no named captures")
	}

	gen := extractorgen.New()
	ext, genErr := gen.Generate(parser, fields)
	if genErr != nil && grammar != "" {
		ext, genErr = gen.GenerateFromGrammar(grammar, fields)
	}
	if genErr == nil {
		rep, err := tool.Evaluate(grammar, ext, lines, fields)
		if err != nil {
			return ExtractorResult{}, err
		}
		out := extractorResult(ext, "generator", 0, fields, rep)
		if out.Accepted {
			return out, nil
		}
		genErr = fmt.Errorf("deterministic extractor success %.2f%%", rep.SuccessPercent)
	}

	if c.cfg.APIKey == "" {
		return ExtractorResult{}, fmt.Errorf("extractor generator failed (%v) and GROQ_API_KEY is not set for LLM fallback", genErr)
	}

	samples := parsedSamples(grammar, lines, 12)
	var last ExtractorResult
	var lastErr error
	for round := 1; round <= extractorRetries; round++ {
		prompt := c.extractorPrompt(captures, fields, samples, last, genErr)
		reply, err := c.completeRaw(ctx, prompt)
		if err != nil {
			return last, err
		}
		mapped, err := tool.ParseMapping(reply, captures, fields)
		if err != nil {
			lastErr = err
			last.Rounds = round
			last.Failures = []string{err.Error()}
			continue
		}
		rep, err := tool.Evaluate(grammar, mapped, lines, fields)
		if err != nil {
			lastErr = err
			last.Rounds = round
			continue
		}
		last = extractorResult(mapped, "llm", round, fields, rep)
		lastErr = nil
		if last.Accepted {
			return last, nil
		}
	}
	if last.Mapping != nil {
		return last, nil
	}
	if lastErr != nil {
		return last, lastErr
	}
	return last, fmt.Errorf("extractor generation did not finish")
}

func extractorResult(ext tool.Extractor, source string, rounds int, fields []string, rep tool.Report) ExtractorResult {
	mapping := ext.Mapping
	if mapping == nil {
		mapping = map[string]string{}
	}
	return ExtractorResult{
		Mapping:        mapping,
		Code:           tool.EmitGo(ext),
		Source:         source,
		Rounds:         rounds,
		Total:          rep.Total,
		Parsed:         rep.Parsed,
		Extracted:      rep.Extracted,
		Failed:         rep.Failed,
		SuccessPercent: rep.SuccessPercent,
		Accepted:       ext.Complete(fields) && rep.Accepted(),
		Unmapped:       ext.Unmapped(fields),
		Failures:       rep.Failures,
	}
}

func (c *Client) extractorPrompt(captures, fields []string, samples []map[string]string, prev ExtractorResult, genErr error) string {
	tmpl := c.readPrompt("extractor_generator.txt", `You map parser capture names onto a metadata schema.
Parser capture names:
{{captures}}
Sample parsed records:
{{parsed_logs}}
Metadata fields that must be extracted:
{{metadata_fields}}
Return a single JSON object. Keys are metadata field names. Values are parser capture names. No prose.`)
	if i := strings.Index(tmpl, "\n===="); i >= 0 {
		tmpl = tmpl[:i]
	}
	body := strings.ReplaceAll(tmpl, "{{captures}}", strings.Join(captures, ", "))
	body = strings.ReplaceAll(body, "{{metadata_fields}}", strings.Join(fields, ", "))
	body = strings.ReplaceAll(body, "{{parsed_logs}}", formatParsedMaps(samples))
	var b strings.Builder
	b.WriteString(strings.TrimSpace(body))
	if genErr != nil {
		b.WriteString("\n\nThe deterministic extractor_generator failed: ")
		b.WriteString(genErr.Error())
	}
	if len(prev.Unmapped) > 0 {
		b.WriteString("\nUnmapped metadata fields: ")
		b.WriteString(strings.Join(prev.Unmapped, ", "))
	}
	if len(prev.Failures) > 0 {
		b.WriteString("\nSample lines that failed extraction:\n")
		b.WriteString(strings.Join(fitPrompt(prev.Failures), "\n"))
	}
	b.WriteString("\n\nReturn a single valid JSON object mapping every metadata field to a capture name. No prose.")
	return b.String()
}

func parsedSamples(ebnf string, lines []string, n int) []map[string]string {
	if n <= 0 {
		n = 8
	}
	g, err := parsergen.ParseEBNF(ebnf)
	if err != nil {
		return nil
	}
	var out []map[string]string
	for _, line := range lines {
		if len(out) >= n {
			break
		}
		caps, err := parsergen.Match(g, line)
		if err != nil || len(caps) == 0 {
			continue
		}
		out = append(out, caps)
	}
	return out
}

func formatParsedMaps(records []map[string]string) string {
	if len(records) == 0 {
		return "(none)"
	}
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return "(none)"
	}
	return string(raw)
}
