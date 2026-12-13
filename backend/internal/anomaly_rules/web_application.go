package anomaly_rules

// WebApplication is OWASP Top 10 + ASVS/WSTG checks on app logs and body indicators.
// Body-indicator rules no-op until metadata includes those fields.
func WebApplication() []Rule {
	return []Rule{
		R("debug-in-prod", "DEBUG or TRACE log level", "low", "owasp", "A05:2021", KindMatch, Spec{
			Where: []Predicate{P("level", "any_contains", []string{"DEBUG", "TRACE"})},
		}),
		R("stack-trace", "Exception stack traces in log messages", "medium", "owasp", "A05:2021", KindMatch, Spec{
			Where: []Predicate{
				P("message", "any_contains", []string{"Traceback", "stack trace", "NullPointerException", "at java.", "at org.springframework"}),
			},
		}),
		R("sql-in-exception", "SQL text leaking in exceptions", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("exception", "any_contains", []string{"select ", "insert into", "syntax error", "SQLException"}),
			},
		}),
		R("auth-failure-message", "Application auth failure bursts", "medium", "owasp", "A07:2021", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where: []Predicate{
				P("message", "any_contains", []string{"authentication failed", "invalid password", "login failed", "unauthorized"}),
			},
			Having: []Predicate{H("count", "", "gte", 15)},
		}),
		R("body-sqli", "SQL keyword class hits in request body indicators", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("body_sql_kw", "gte", 1)},
		}),
		R("body-xss", "XSS keyword class hits in request body indicators", "medium", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("body_xss_kw", "gte", 1)},
		}),
		R("body-ssti", "SSTI class hits in request body indicators", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("body_ssti", "gte", 1)},
		}),
		R("body-jndi", "JNDI/Log4Shell class hits in request body indicators", "critical", "owasp", "A06:2021", KindMatch, Spec{
			Where: []Predicate{P("body_jndi", "gte", 1)},
		}),
		R("body-nested-encoding", "Nested URL/base64 decoding in the body", "medium", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("body_decode_layers", "gte", 2)},
		}),
		R("body-high-entropy", "High-entropy large body (packed or exfil-shaped)", "medium", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("body_entropy", "gte", 5),
				P("body_bytes", "gte", 4096),
			},
		}),
		R("body-deep-json", "Unusually deep JSON (parameter pollution / injection bulk)", "low", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("body_json_depth", "gte", 8)},
		}),
		R("body-magic-mismatch", "Declared content type does not match file magic", "medium", "owasp", "A05:2021", KindMatch, Spec{
			Where: []Predicate{P("body_magic_mismatch", "eq", "1")},
		}),
		R("body-pii-card", "Payment-card shaped tokens in the body (indicator only; raw PAN is not stored)", "high", "owasp", "A04:2021", KindMatch, Spec{
			Where: []Predicate{P("pii_card", "eq", "1")},
		}),
		R("path-trav-message", "Path traversal in app log message", "high", "owasp", "A01:2021", KindMatch, Spec{
			Where: []Predicate{P("message", "any_contains", []string{"../", "/etc/passwd"})},
		}),
	}
}
