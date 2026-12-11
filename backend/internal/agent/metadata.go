package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	metadataSampleCap = 25
	maxMetadataFields = 15
)

// GenerateMetadataFields runs the dynamic metadata prompt on sample log lines
// and returns up to 15 security-relevant field names.
func (c *Client) GenerateMetadataFields(ctx context.Context, appType string, lines []string) ([]string, error) {
	if c.cfg.APIKey == "" {
		return nil, fmt.Errorf("GROQ_API_KEY is not set")
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("no log lines to analyze")
	}
	picked, _ := splitSample(lines, metadataSampleCap)
	prompt := c.metadataPrompt(appType, fitPrompt(picked))
	reply, err := c.completeRaw(ctx, prompt)
	if err != nil {
		return nil, err
	}
	return parseMetadataFields(reply)
}

func (c *Client) metadataPrompt(appType string, logs []string) string {
	tmpl := c.readPrompt("dyanmic_metadata_identtify.txt", `You are a cybersecurity expert.
From the application logs of {{application_type}} what metadata fields you will extract so that you can debug a security incident.
Keep the cardinality of the field set less than 15.

sample application logs {{insert_logs}}

return a single json output.`)
	if i := strings.Index(tmpl, "\n===="); i >= 0 {
		tmpl = tmpl[:i]
	}
	if strings.TrimSpace(appType) == "" {
		appType = "application"
	}
	joined := strings.Join(logs, "\n")
	body := strings.ReplaceAll(tmpl, "{{application_type}}", appType)
	hasLogPlaceholder := strings.Contains(body, "{{insert_logs}}") ||
		strings.Contains(body, "{{parsed_logs}}") ||
		strings.Contains(body, "{{logs..}}")
	body = strings.ReplaceAll(body, "{{insert_logs}}", joined)
	body = strings.ReplaceAll(body, "{{parsed_logs}}", joined)
	body = strings.ReplaceAll(body, "{{logs..}}", joined)

	var b strings.Builder
	b.WriteString(strings.TrimSpace(body))
	if !hasLogPlaceholder {
		b.WriteString("\n\nsample application logs\n")
		b.WriteString(joined)
	}
	b.WriteString("\n\nReturn a single valid JSON object whose keys are the metadata field names (at most 15 keys). No prose.")
	return b.String()
}

func parseMetadataFields(reply string) ([]string, error) {
	s := stripCodeFence(reply)
	if keys, ok := decodeOrderedObjectKeys(s); ok {
		if fields := capMetadataFields(keys); len(fields) > 0 {
			return fields, nil
		}
	}
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			sub := s[i : j+1]
			if keys, ok := decodeOrderedObjectKeys(sub); ok {
				if fields := capMetadataFields(keys); len(fields) > 0 {
					return fields, nil
				}
			}
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(sub, "{"), "}"))
			if fields := capMetadataFields(splitFieldTokens(inner)); len(fields) > 0 {
				return fields, nil
			}
		}
	}
	if i := strings.Index(s, "["); i >= 0 {
		if j := strings.LastIndex(s, "]"); j > i {
			var arr []string
			if json.Unmarshal([]byte(s[i:j+1]), &arr) == nil {
				if fields := capMetadataFields(arr); len(fields) > 0 {
					return fields, nil
				}
			}
		}
	}
	fields := capMetadataFields(splitFieldTokens(s))
	if len(fields) == 0 {
		msg := s
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return nil, fmt.Errorf("could not parse metadata fields from %q", msg)
	}
	return fields, nil
}

func stripCodeFence(reply string) string {
	s := strings.TrimSpace(reply)
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			head := strings.TrimSpace(rest[:nl])
			if head == "" || (!strings.ContainsAny(head, "{[") && !strings.Contains(head, ":")) {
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

// decodeOrderedObjectKeys extracts top-level keys of a JSON object in source order.
func decodeOrderedObjectKeys(raw string) ([]string, bool) {
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	tok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, false
	}
	var keys []string
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, false
		}
		var val any
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		keys = append(keys, key)
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, false
	}
	if end, ok := endTok.(json.Delim); !ok || end != '}' {
		return nil, false
	}
	return keys, len(keys) > 0
}

var metadataFieldToken = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]*`)

func splitFieldTokens(s string) []string {
	s = strings.ReplaceAll(s, "..", "")
	return metadataFieldToken.FindAllString(s, -1)
}

func capMetadataFields(in []string) []string {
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
