package anomaly_rules

// WebServer is the OWASP Top 10:2021 + CRS-class pack for nginx/apache access metadata.
func WebServer() []Rule {
	return []Rule{
		R("path-traversal", "Path traversal in the URL", "high", "owasp", "A01:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"../", "..\\", "%2e%2e", "%252e"}),
			},
		}),
		R("local-file-include", "LFI probes for /etc/passwd or Windows system paths", "high", "owasp", "A01:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"/etc/passwd", "windows\\win.ini", "/etc/shadow"}),
			},
		}),
		R("admin-forced-browse", "Forced browsing of admin or sensitive consoles", "medium", "owasp", "A01:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"/wp-admin", "/phpmyadmin", "/server-status", "/.git", "/admin"}),
			},
		}),
		R("unsafe-http-method", "Write or tunnel HTTP methods unusual for a public site", "medium", "owasp", "A01:2021", KindMatch, Spec{
			Where: []Predicate{
				P("method", "in", []string{"PUT", "DELETE", "CONNECT", "TRACE", "TRACK"}),
			},
		}),
		R("sql-injection", "SQLi tokens in the URL (CRS-942)", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"union select", "' or 1=1", "' or '1'='1", "sleep(", "benchmark(", "-- ", "xp_cmdshell"}),
			},
		}),
		R("xss-probe", "XSS tokens in the URL (CRS-941)", "medium", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"<script", "javascript:", "onerror=", "onload="}),
			},
		}),
		R("command-injection", "OS command injection tokens in the URL (CRS-932)", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{";wget", "; curl", "|bash", "`id`", "$(id)", "/bin/sh"}),
			},
		}),
		R("ssti-probe", "Template injection tokens in the URL", "high", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"{{", "${", "freemarker", "jinja"}),
			},
		}),
		R("crlf-injection", "CRLF injection in the URL", "medium", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"%0d%0a", "%0a%0d"}),
			},
		}),
		R("sensitive-file", "Backup, env, or phpinfo exposure probes", "medium", "owasp", "A05:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{".env", ".git/", ".bak", ".sql", "phpinfo", "web.config"}),
			},
		}),
		R("scanner-user-agent", "Known pentest / scanner user agents including ARTEX toolchain", "medium", "owasp", "A06:2021", KindMatch, Spec{
			Where: []Predicate{
				P("user_agent", "any_contains", []string{
					"sqlmap", "nuclei", "httpx", "katana", "ffuf", "dalfox", "nmap", "nikto",
					"gobuster", "feroxbuster", "dirbuster", "zgrab", "masscan", "burp", "zap",
					"artex", "wpscan",
				}),
			},
		}),
		R("bot-user-agent", "Known crawler and bot user agents", "low", "owasp", "A06:2021", KindMatch, Spec{
			Where: []Predicate{
				P("user_agent", "any_contains", botUserAgents),
			},
		}),
		R("log4shell", "Log4Shell JNDI lookup in URL or user agent", "critical", "owasp", "A06:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"${jndi", "${${"}),
			},
		}),
		R("known-rce-path", "Well-known RCE paths (Struts, Spring4Shell, ThinkPHP)", "high", "owasp", "A06:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"struts", "spring.cloud.function", "thinkphp", "/_framework/"}),
			},
		}),
		R("ssrf-probe", "SSRF to cloud metadata or loopback in the URL", "high", "owasp", "A10:2021", KindMatch, Spec{
			Where: []Predicate{
				P("endpoint", "any_contains", []string{"169.254.169.254", "metadata.google.internal", "localhost", "127.0.0.1", "file://"}),
			},
		}),
		R("auth-failure-burst", "401/403 burst on login-like paths", "medium", "owasp", "A07:2021", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where: []Predicate{
				P("status_code", "in", []string{"401", "403"}),
				P("endpoint", "any_contains", []string{"/login", "/wp-login", "/signin", "/oauth", "/auth"}),
			},
			Having: []Predicate{H("count", "", "gte", 20)},
		}),
		R("recon-404-flood", "Many 404s from one IP in 5 minutes", "low", "owasp", "A01:2021", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where:   []Predicate{P("status_code", "eq", "404")},
			Having:  []Predicate{H("count", "", "gte", 40)},
		}),
		R("endpoint-enum", "Many distinct endpoints from one IP", "medium", "owasp", "A01:2021", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Having:  []Predicate{H("uniq", "endpoint", "gte", 40)},
		}),
		R("error-spike", "HTTP 500 spike from one IP", "medium", "owasp", "A05:2021", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where:   []Predicate{P("status_code", "prefix", "5")},
			Having:  []Predicate{H("count", "", "gte", 15)},
		}),
		R("large-request", "Unusually large request_size", "low", "owasp", "A03:2021", KindMatch, Spec{
			Where: []Predicate{P("request_size", "gte", 1000000)},
		}),
	}
}
