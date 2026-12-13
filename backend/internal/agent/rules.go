package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/darkflare/backend/internal/anomaly_rules"
)

const ruleRetries = 3
const maxLLMRules = 8

func (c *Client) GenerateRules(ctx context.Context, appType string, fields, builtin, logs []string) ([]anomaly_rules.Rule, error) {
	if c.cfg.APIKey == "" {
		return nil, fmt.Errorf("GROQ_API_KEY is not set")
	}
	allowed := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			allowed[f] = true
		}
	}
	picked, _ := splitSample(logs, 100)
	prompt := c.rulePrompt(appType, fields, builtin, fitPrompt(picked))
	var lastErr error
	for round := 1; round <= ruleRetries; round++ {
		reply, err := c.completeRaw(ctx, prompt)
		if err != nil {
			return nil, err
		}
		rules, err := parseLLMRules(reply, allowed, builtin)
		if err != nil {
			lastErr = err
			continue
		}
		return rules, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no valid rules")
	}
	return nil, lastErr
}

func (c *Client) rulePrompt(appType string, fields, builtin, logs []string) string {
	tmpl := c.readPrompt("rule_generator.txt", `Propose extra SIEM rules for {{application_type}}.
Fields: {{metadata_fields}}
Builtin: {{builtin_rules}}
Logs: {{insert_logs}}
Return a JSON array.`)
	if strings.TrimSpace(appType) == "" {
		appType = "application"
	}
	body := strings.ReplaceAll(tmpl, "{{application_type}}", appType)
	body = strings.ReplaceAll(body, "{{metadata_fields}}", strings.Join(fields, ", "))
	body = strings.ReplaceAll(body, "{{builtin_rules}}", strings.Join(builtin, "\n"))
	joined := strings.Join(logs, "\n")
	body = strings.ReplaceAll(body, "{{insert_logs}}", joined)
	return strings.TrimSpace(body) + "\n\nReturn a single JSON array. No prose."
}

func parseLLMRules(reply string, allowed map[string]bool, builtin []string) ([]anomaly_rules.Rule, error) {
	s := stripCodeFence(reply)
	arr := extractJSONArray(s)
	if arr == "" {
		return nil, fmt.Errorf("no JSON array in model reply")
	}
	var raw []struct {
		Name        string             `json:"name"`
		Description string             `json:"description"`
		Severity    string             `json:"severity"`
		Framework   string             `json:"framework"`
		FrameworkID string             `json:"framework_id"`
		Kind        string             `json:"kind"`
		Spec        anomaly_rules.Spec `json:"spec"`
	}
	if err := json.Unmarshal([]byte(arr), &raw); err != nil {
		return nil, err
	}
	seenBuiltin := map[string]bool{}
	for _, n := range builtin {
		seenBuiltin[strings.ToLower(strings.TrimSpace(n))] = true
	}
	var out []anomaly_rules.Rule
	seen := map[string]bool{}
	for _, r := range raw {
		name := strings.TrimSpace(r.Name)
		if name == "" || seen[strings.ToLower(name)] || seenBuiltin[strings.ToLower(name)] {
			continue
		}
		if r.Spec.Kind == "" {
			r.Spec.Kind = r.Kind
		}
		if r.Spec.Kind == "" {
			r.Spec.Kind = anomaly_rules.KindMatch
		}
		if err := anomaly_rules.ValidateSpec(r.Spec, allowed); err != nil {
			continue
		}
		sev := strings.ToLower(r.Severity)
		switch sev {
		case "low", "medium", "high", "critical":
		default:
			sev = "medium"
		}
		seen[strings.ToLower(name)] = true
		out = append(out, anomaly_rules.Rule{
			Name:        name,
			Description: r.Description,
			Severity:    sev,
			Kind:        r.Spec.Kind,
			Framework:   r.Framework,
			FrameworkID: r.FrameworkID,
			Source:      anomaly_rules.SourceLLM,
			Enabled:     true,
			Spec:        r.Spec,
		})
		if len(out) >= maxLLMRules {
			break
		}
	}
	return out, nil
}

func extractJSONArray(s string) string {
	i := strings.Index(s, "[")
	j := strings.LastIndex(s, "]")
	if i >= 0 && j > i {
		return s[i : j+1]
	}
	return ""
}
