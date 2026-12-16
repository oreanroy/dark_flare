package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type AppIdentity struct {
	Type    string `json:"application_type"`
	SubType string `json:"application_sub_type"`
}

func (a AppIdentity) String() string {
	if a.SubType == "" {
		return a.Type
	}
	return a.Type + "/" + a.SubType
}

// identifyAppType samples log lines and asks the model which application family they belong to.
func identifyAppType(ctx context.Context, llm chatter, lines []string, log *runLog) (AppIdentity, error) {
	picked, _ := sample(lines)
	prompt := identifyPrompt(fitPrompt(picked))
	log.Printf("identify app type sample=%d", len(picked))
	reply, err := llm.Complete(ctx, prompt)
	if err != nil {
		return AppIdentity{}, err
	}
	id, err := parseAppIdentity(reply)
	if err != nil {
		return AppIdentity{}, err
	}
	log.Printf("identified type=%s subtype=%s", id.Type, id.SubType)
	return id, nil
}

func identifyPrompt(logs []string) string {
	tmpl := identifyTemplate()
	body := strings.ReplaceAll(tmpl, "{{log lines..}}", strings.Join(logs, "\n"))
	return body + "\nReturn only the object in the requested format.\n"
}

func identifyTemplate() string {
	raw, err := os.ReadFile(filepath.Join(findPromptDir(), "identify_application_type.txt"))
	if err != nil {
		return `You are software engineering expert. Please look at some of the application logs
{{log lines..}}
and help me identify what kind of application is this among these.
web server
    nginx, apache
Web application
    flask, django, spring
database
    postgres, rds, sqlite, redis
API gateway
    kong, tyk

once you have identified it just return the response in this format.

{application_type:web_server
application_sub_type:nginx}`
	}
	text := string(raw)
	if i := strings.Index(strings.ToLower(text), "open questions"); i >= 0 {
		text = text[:i]
	}
	return strings.TrimSpace(text)
}

var (
	identJSON   = regexp.MustCompile(`(?s)\{[^{}]*application_type[^{}]*\}`)
	identKVType = regexp.MustCompile(`(?i)application_type\s*[:=]\s*"?([a-z0-9_]+)"?`)
	identKVSub  = regexp.MustCompile(`(?i)application_sub_type\s*[:=]\s*"?([a-z0-9_]+)"?`)
)

func parseAppIdentity(reply string) (AppIdentity, error) {
	s := strings.TrimSpace(extractGrammar(reply))
	var parsed AppIdentity
	if json.Unmarshal([]byte(s), &parsed) == nil && parsed.Type != "" {
		return normalizeIdentity(parsed), nil
	}
	if rec := identJSON.FindString(s); rec != "" {
		if json.Unmarshal([]byte(rec), &parsed) == nil && parsed.Type != "" {
			return normalizeIdentity(parsed), nil
		}
	}
	var id AppIdentity
	if m := identKVType.FindStringSubmatch(s); len(m) == 2 {
		id.Type = m[1]
	}
	if m := identKVSub.FindStringSubmatch(s); len(m) == 2 {
		id.SubType = m[1]
	}
	if id.Type == "" {
		return AppIdentity{}, fmt.Errorf("could not parse application type from %q", truncate(s, 200))
	}
	return normalizeIdentity(id), nil
}

func normalizeIdentity(id AppIdentity) AppIdentity {
	id.Type = strings.ToLower(strings.TrimSpace(id.Type))
	id.SubType = strings.ToLower(strings.TrimSpace(id.SubType))
	switch id.Type {
	case "webserver":
		id.Type = "web_server"
	case "webapplication", "web_app":
		id.Type = "web_application"
	case "apigateway", "api_gw":
		id.Type = "api_gateway"
	}
	switch id.SubType {
	case "ngnix":
		id.SubType = "nginx"
	case "sqllite":
		id.SubType = "sqlite"
	}
	return id
}
