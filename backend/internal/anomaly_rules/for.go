package anomaly_rules

import "strings"

// For returns the compiled-in base pack for an application type/subtype.
func For(appType, subtype string) []Rule {
	t := strings.ToLower(strings.TrimSpace(appType))
	sub := strings.ToLower(strings.TrimSpace(subtype))
	switch t {
	case "web_server":
		return WebServer()
	case "web_application":
		return WebApplication()
	case "api_gateway":
		return APIGateway()
	case "database":
		if sub == "redis" {
			return Redis()
		}
		return Database()
	default:
		return nil
	}
}

// Names returns builtin rule names for a type, used to keep LLM extras from duplicating them.
func Names(appType, subtype string) []string {
	pack := For(appType, subtype)
	out := make([]string, 0, len(pack))
	for _, r := range pack {
		out = append(out, r.Name)
	}
	return out
}
