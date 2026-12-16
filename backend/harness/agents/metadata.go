package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/darkflare/harness/tools/parsergen"
)

const maxMetadataFields = 15

type MetadataFields struct {
	Fields []string `json:"fields"`
}

// identifyMetadata runs the dynamic metadata prompt on parsed log records
// and returns the field names that matter for security analysis.
func identifyMetadata(ctx context.Context, llm chatter, appType string, parsed []map[string]string, log *runLog) ([]string, error) {
	if len(parsed) == 0 {
		return nil, fmt.Errorf("no parsed logs")
	}
	prompt := metadataPrompt(appType, parsed)
	log.Printf("identify metadata app=%s records=%d", appType, len(parsed))
	reply, err := llm.Complete(ctx, prompt)
	if err != nil {
		return nil, err
	}
	fields, err := parseMetadataFields(reply)
	if err != nil {
		return nil, err
	}
	log.Printf("metadata fields=%s", strings.Join(fields, ", "))
	return fields, nil
}

func metadataPrompt(appType string, parsed []map[string]string) string {
	tmpl := metadataTemplate()
	formatted := formatParsedLogs(parsed)
	hasPlaceholder := strings.Contains(tmpl, "{{parsed_logs}}") ||
		strings.Contains(tmpl, "{{logs..}}") ||
		strings.Contains(tmpl, "{{insert_logs}}")
	body := strings.ReplaceAll(tmpl, "{{application_type}}", appType)
	body = strings.ReplaceAll(body, "{{parsed_logs}}", formatted)
	body = strings.ReplaceAll(body, "{{logs..}}", formatted)
	body = strings.ReplaceAll(body, "{{insert_logs}}", formatted)
	var b strings.Builder
	b.WriteString(body)
	if !hasPlaceholder {
		b.WriteString("\n\nHere are some parsed log records:\n")
		b.WriteString(formatted)
		b.WriteByte('\n')
	}
	b.WriteString("\nReturn a single JSON object whose keys are the metadata field names, at most 15 keys. No prose.\n")
	return b.String()
}

func metadataTemplate() string {
	raw, err := os.ReadFile(filepath.Join(findPromptDir(), "dyanmic_metadata_identtify.txt"))
	if err != nil {
		return `You are a cybersecurity expert.
From the application logs of {{application_type}} what metadata fields you will extract so that you can debug a security incident.
Keep the cardinality of the field set less than 15.
Here are parsed records:
{{parsed_logs}}
return a single json output.`
	}
	tmpl := string(raw)
	if i := strings.Index(tmpl, "\n===="); i >= 0 {
		tmpl = tmpl[:i]
	}
	return strings.TrimSpace(tmpl)
}

func formatParsedLogs(parsed []map[string]string) string {
	const max = 25
	if len(parsed) > max {
		parsed = parsed[:max]
	}
	var b strings.Builder
	for _, rec := range parsed {
		trim := make(map[string]string, len(rec))
		for k, v := range rec {
			if len(v) > 240 {
				v = v[:240] + "…"
			}
			trim[k] = v
		}
		enc, err := json.Marshal(trim)
		if err != nil {
			continue
		}
		b.Write(enc)
		b.WriteByte('\n')
	}
	s := b.String()
	if len(s) > maxPromptChars {
		s = s[:maxPromptChars]
	}
	return s
}

func parsedRecords(ebnf string, lines []string, limit int) []map[string]string {
	if limit <= 0 {
		limit = 25
	}
	grammar, err := parsergen.ParseEBNF(ebnf)
	if err != nil {
		return nil
	}
	var out []map[string]string
	for _, line := range lines {
		caps, err := parsergen.Match(grammar, line)
		if err != nil || len(caps) == 0 {
			continue
		}
		out = append(out, caps)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func parseMetadataFields(reply string) ([]string, error) {
	s := strings.TrimSpace(extractGrammar(reply))
	if obj, ok := decodeFieldObject(s); ok {
		return capFields(obj), nil
	}
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			if obj, ok := decodeFieldObject(s[i : j+1]); ok {
				return capFields(obj), nil
			}
		}
	}
	if i := strings.Index(s, "["); i >= 0 {
		if j := strings.LastIndex(s, "]"); j > i {
			var arr []string
			if json.Unmarshal([]byte(s[i:j+1]), &arr) == nil && len(arr) > 0 {
				return capFields(arr), nil
			}
		}
	}
	names := splitFieldTokens(s)
	if len(names) == 0 {
		return nil, fmt.Errorf("could not parse metadata fields from %q", truncate(s, 200))
	}
	return capFields(names), nil
}

func decodeFieldObject(raw string) ([]string, bool) {
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) == nil && len(obj) > 0 {
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		return keys, true
	}
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "{"), "}"))
	if inner == "" {
		return nil, false
	}
	parts := splitFieldTokens(inner)
	if len(parts) == 0 {
		return nil, false
	}
	return parts, true
}

var fieldToken = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]*`)

func splitFieldTokens(s string) []string {
	s = strings.ReplaceAll(s, "..", "")
	return fieldToken.FindAllString(s, -1)
}

func capFields(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, name := range in {
		name = strings.ToLower(strings.TrimSpace(name))
		name = strings.ReplaceAll(name, "-", "_")
		if name == "" || seen[name] {
			continue
		}
		switch name {
		case "application_type", "json", "example", "fields":
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) >= maxMetadataFields {
			break
		}
	}
	return out
}
