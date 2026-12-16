package anomaly_rules

// APIGateway is the OWASP API Security Top 10:2023 pack for gateway logs.
func APIGateway() []Rule {
	return []Rule{
		R("consumer-403-ratio", "High 403/404 volume from one consumer (BOLA-shaped)", "medium", "owasp-api", "API1:2023", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where:   []Predicate{P("status_code", "in", []string{"403", "404"})},
			Having:  []Predicate{H("count", "", "gte", 30)},
		}),
		R("auth-401-burst", "Broken authentication: 401 burst", "medium", "owasp-api", "API2:2023", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where:   []Predicate{P("status_code", "eq", "401")},
			Having:  []Predicate{H("count", "", "gte", 20)},
		}),
		R("rate-abuse", "Unrestricted resource consumption: request flood", "medium", "owasp-api", "API4:2023", KindAggregate, Spec{
			Window:  "1m",
			GroupBy: []string{"client_ip"},
			Having:  []Predicate{H("count", "", "gte", 120)},
		}),
		R("privileged-method", "PUT/DELETE/PATCH on admin-like routes", "high", "owasp-api", "API5:2023", KindMatch, Spec{
			Where: []Predicate{
				P("method", "in", []string{"PUT", "DELETE", "PATCH"}),
				P("endpoint", "any_contains", []string{"/admin", "/internal", "/manage"}),
			},
		}),
		R("debug-surface", "Swagger/OpenAPI/GraphiQL exposed", "low", "owasp-api", "API8:2023", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"/swagger", "/openapi", "/graphiql", "/api-docs"}),
			},
		}),
		R("scanner-user-agent", "Known scanner user agents on the gateway", "medium", "owasp-api", "API8:2023", KindMatch, Spec{
			Where: []Predicate{
				P("user_agent", "any_contains", []string{"sqlmap", "nuclei", "ffuf", "httpx", "katana", "artex", "burp", "zap"}),
			},
		}),
		R("bot-user-agent", "Known crawler and bot user agents on the gateway", "low", "owasp-api", "API8:2023", KindMatch, Spec{
			Where: []Predicate{
				P("user_agent", "any_contains", botUserAgents),
			},
		}),
		R("recon-404-flood", "Many 404s from one IP in 5 minutes", "low", "owasp-api", "API1:2023", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where:   []Predicate{P("status_code", "eq", "404")},
			Having:  []Predicate{H("count", "", "gte", 40)},
		}),
		R("endpoint-enum", "Many distinct endpoints from one IP", "medium", "owasp-api", "API1:2023", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Having:  []Predicate{H("uniq", "endpoint", "gte", 40)},
		}),
		R("body-ssrf", "SSRF-shaped tokens in body indicators", "high", "owasp-api", "API7:2023", KindMatch, Spec{
			Where: []Predicate{P("body_ssrf_kw", "gte", 1)},
		}),
	}
}
