package extractorgen

import (
	"fmt"
	"strings"

	tool "github.com/darkflare/harness/tools/extractorgen"
)

// ExtractorGenerator builds a deterministic extractor from parser source and metadata fields.
// If Generate fails, callers should fall back to an LLM.
type ExtractorGenerator struct{}

func New() *ExtractorGenerator { return &ExtractorGenerator{} }

// Generate maps parser captures onto metadata fields without calling an LLM.
func (g *ExtractorGenerator) Generate(parser string, metadata []string) (tool.Extractor, error) {
	if g == nil {
		g = New()
	}
	fields := clean(metadata)
	if len(fields) == 0 {
		return tool.Extractor{}, fmt.Errorf("metadata fields are required")
	}
	captures := tool.CapturesFromParser(parser)
	if len(captures) == 0 {
		captures = tool.CapturesFromGrammar(parser)
	}
	if len(captures) == 0 {
		return tool.Extractor{}, fmt.Errorf("parser has no named captures")
	}
	ext := tool.Generate(captures, fields)
	if !ext.Complete(fields) {
		return ext, fmt.Errorf("extractor could not map fields: %s", strings.Join(ext.Unmapped(fields), ", "))
	}
	return ext, nil
}

// GenerateFromGrammar is used when only the EBNF is available.
func (g *ExtractorGenerator) GenerateFromGrammar(ebnf string, metadata []string) (tool.Extractor, error) {
	if g == nil {
		g = New()
	}
	fields := clean(metadata)
	if len(fields) == 0 {
		return tool.Extractor{}, fmt.Errorf("metadata fields are required")
	}
	captures := tool.CapturesFromGrammar(ebnf)
	if len(captures) == 0 {
		return tool.Extractor{}, fmt.Errorf("parser has no named captures")
	}
	ext := tool.Generate(captures, fields)
	if !ext.Complete(fields) {
		return ext, fmt.Errorf("extractor could not map fields: %s", strings.Join(ext.Unmapped(fields), ", "))
	}
	return ext, nil
}

func clean(fields []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}
