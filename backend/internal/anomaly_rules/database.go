package anomaly_rules

// Database is the OWASP Database Security Cheat Sheet + CIS log-visible subset (Postgres/SQLite/RDS).
func Database() []Rule {
	return []Rule{
		R("failed-login", "Failed database authentication", "medium", "owasp-db", "access-control", KindMatch, Spec{
			Where: []Predicate{
				P("message", "any_contains", []string{"password authentication failed", "FATAL:  password", "login failed", "access denied"}),
			},
		}),
		R("auth-brute", "Repeated failed logins from one client", "high", "cis-postgres", "failed-login", KindAggregate, Spec{
			Window:  "5m",
			GroupBy: []string{"client_ip"},
			Where: []Predicate{
				P("message", "any_contains", []string{"password authentication failed", "login failed", "access denied"}),
			},
			Having: []Predicate{H("count", "", "gte", 10)},
		}),
		R("privileged-ddl", "GRANT/DROP/ALTER ROLE/CREATE USER", "high", "owasp-db", "least-privilege", KindMatch, Spec{
			Where: []Predicate{
				P("query", "any_contains", []string{"drop table", "drop database", "alter role", "create user", "grant all", "grant "}),
			},
		}),
		R("data-exfil", "COPY, dump, or file-read helpers", "high", "owasp-db", "exfil", KindMatch, Spec{
			Where: []Predicate{
				P("query", "any_contains", []string{"copy ", "pg_read_file", "lo_import", "into outfile", ".dump"}),
			},
		}),
		R("superuser-remote", "postgres/superuser from a non-local client", "medium", "cis-postgres", "superuser", KindMatch, Spec{
			Where: []Predicate{
				P("user", "eq", "postgres"),
			},
		}),
		R("injection-syntax", "Syntax-error / injection-looking statements", "medium", "owasp-db", "injection", KindMatch, Spec{
			Where: []Predicate{
				P("message", "any_contains", []string{"syntax error", "unterminated", "union select"}),
			},
		}),
	}
}

// Redis is CIS Redis + cheat-sheet dangerous commands.
func Redis() []Rule {
	return []Rule{
		R("redis-config", "CONFIG command", "high", "cis-redis", "config", KindMatch, Spec{
			Where: []Predicate{P("command", "any_contains", []string{"CONFIG"})},
		}),
		R("redis-flush", "FLUSHALL/FLUSHDB", "high", "cis-redis", "flush", KindMatch, Spec{
			Where: []Predicate{P("command", "any_contains", []string{"FLUSHALL", "FLUSHDB"})},
		}),
		R("redis-debug", "DEBUG or MODULE LOAD", "high", "cis-redis", "debug", KindMatch, Spec{
			Where: []Predicate{P("command", "any_contains", []string{"DEBUG", "MODULE LOAD"})},
		}),
		R("redis-replica", "SLAVEOF/REPLICAOF", "high", "cis-redis", "replication", KindMatch, Spec{
			Where: []Predicate{P("command", "any_contains", []string{"SLAVEOF", "REPLICAOF"})},
		}),
		R("redis-auth-fail", "Redis AUTH failures", "medium", "owasp-db", "access-control", KindMatch, Spec{
			Where: []Predicate{P("message", "any_contains", []string{"invalid password", "NOAUTH", "AUTH failed"})},
		}),
	}
}
