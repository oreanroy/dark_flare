# Detection rule engine

Dark Flare already extracts nginx metadata into ClickHouse `parsed_events.fields` (JSON). CRUD stubs for global `rules` exist in [`backend/internal/store/store.go`](../../backend/internal/store/store.go) but there is **no `rules` migration**. Split sources of truth:

- **Base rules** — compiled into the binary under [`backend/internal/anomaly_rules/`](../../backend/internal/anomaly_rules/) (one pack per application type). Not copied into SQLite.
- **Additional rules** — per application, LLM-generated (and any user extras), stored in SQLite `application_rules`.

The scanner unions `anomaly_rules.For(type, subtype)` with enabled SQLite rows for that `application_id`.

```mermaid
flowchart LR
  packs[anomaly_rules in Go] --> scanner[Rule scanner]
  llmPrompt[LLM extras] --> sqliteRules[SQLite application_rules]
  sqliteRules --> scanner
  syncer[Log sync] --> parsedEvents[CH parsed_events]
  parsedEvents --> scanner
  scanner --> findings[CH security_findings]
```

Later superseded for *when* scans run: see [`analysis_heartbeat_jobs.md`](analysis_heartbeat_jobs.md) (dedicated analyse beat, incidents). This plan is the rule packs, spec compiler, and findings table.

## Rule format (safe for LLM)

Do **not** let the LLM emit ClickHouse SQL. Each rule is JSON compiled by Go into a parameterized query over `JSONExtractString(fields, …)`:

```json
{
  "kind": "match",
  "severity": "high",
  "where": [
    { "field": "endpoint", "op": "ilike", "value": "%../%" }
  ]
}
```

Aggregates (rate / recon) use the same schema:

```json
{
  "kind": "aggregate",
  "window": "5m",
  "group_by": ["client_ip"],
  "where": [{ "field": "status_code", "op": "prefix", "value": "4" }],
  "having": [{ "metric": "count", "op": "gte", "value": 50 }]
}
```

Allowed ops: `eq`, `ne`, `contains`, `ilike`, `prefix`, `in`, `gt`/`gte`/`lt`/`lte`. Field names must be in that application's metadata schema. Regex is omitted in v1 (ReDoS / prompt injection). Cap ~8 LLM rules per generate call.

## SQLite: `application_rules` (extras only)

Do **not** persist the base pack. New migration (leave the unused global `rules` stub unused). Table `application_rules`:

- `id`, `application_id` (FK, cascade)
- `name`, `description`, `severity`, `kind`
- `framework`, `framework_id` (optional, from LLM)
- `spec` (JSON, same shape as code rules)
- `enabled`
- `created_at`, `updated_at`
- unique `(application_id, name)`

Regenerate LLM rules: delete extras for that app (or replace by name), insert the new set. Enable/disable applies to extras only; base rules are always loaded from code.

API: `GET/POST /api/v1/applications/:id/rules` lists **code pack + sqlite extras** (tag `source: builtin|llm`). Generate/patch/delete only affect SQLite rows.

Also `rule_scans`: `application_id`, `last_rule_scan_at`, `last_scanned_ts`. Replaced later by `analyse_jobs`.

### README

Update [`README.md`](../../README.md) control-plane tables to include:

```
- application_rules
  - id
  - application_id
  - name
  - description
  - severity
  - kind
  - framework
  - framework_id
  - spec
  - enabled
  - created_at
  - updated_at
```

Note in the README that the **base anomaly rule set lives in application code** (`anomaly_rules` per `type`/`subtype`); this table is **additional, application-specific** rules only. Under Analytics DB, add `security_findings` next to `parsed_events`.

## Builtin packs (one catalog per application type)

OWASP Top 10 is the HTTP/app list. Other Dark Flare types have **different** canonical catalogs. Each builtin rule stores `framework` + `framework_id` (not only `owasp`) so findings group correctly.

| Dark Flare type | Primary catalog | Also use |
|---|---|---|
| `web_server` (nginx, apache) | [OWASP Top 10:2021](https://owasp.org/Top10/) + [OWASP CRS](https://coreruleset.org/) class names (not a full CRS port) | WSTG recon/injection chapters |
| `web_application` (flask, django, spring) | OWASP Top 10:2021 + selected [ASVS](https://owasp.org/www-project-application-security-verification-standard/) / [WSTG](https://owasp.org/www-project-web-security-testing-guide/) checks that show up in **app logs** (exceptions, debug, auth failures) | CWE Top 25 |
| `api_gateway` (kong, tyk) | [OWASP API Security Top 10:2023](https://owasp.org/API-Security/) | |
| `database` postgres / rds / sqlite | [OWASP Database Security Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Database_Security_Cheat_Sheet.html) + [CIS PostgreSQL](https://www.cisecurity.org/benchmark/postgresql) (log-visible subset) | MITRE ATT&CK credential access on DBs |
| `database` redis | CIS Redis (unauthorized `CONFIG`/`FLUSHALL`/`DEBUG`/`SLAVEOF`) + cheat-sheet access control | |

There is no single “OWASP Top 10 for Postgres.” CIS + the OWASP DB cheat sheet is the usual pair. We still only encode signatures that can fire on **extracted log metadata**, not full CIS audits (those need config, not logs).

### `web_server` — OWASP Top 10 on access logs

Fields today: `client_ip`, `endpoint`, `method`, `status_code`, `request_size`, `user_agent`, `timestamp`. Cover every Top 10 category that can fire on those; CRS is a **class** tag (`CRS-942` SQLi, `CRS-941` XSS, `CRS-930` LFI, `CRS-932` RCE, `CRS-943` session) not hundreds of ModSecurity rules.

- **A01 Broken Access Control**: path traversal (`../`, `%2e%2e`); LFI (`/etc/passwd`); forced browsing (`/admin`, `/wp-admin`, `/phpmyadmin`, `/server-status`, `/.git`); `PUT`/`DELETE`/`CONNECT`.
- **A03 Injection**: SQLi, XSS, command injection, SSTI, CRLF in `endpoint` (CRS 942/941/932).
- **A05 Security Misconfiguration**: TRACE/TRACK; `.env`/`.git`/`.bak`/`.sql`/`phpinfo`.
- **A06 Vulnerable Components**: scanner UAs (below); Log4Shell `${jndi`, Spring4Shell, Struts, ThinkPHP in path or UA.
- **A07 Identification and Authentication Failures**: 401/403 burst on `/login`, `/wp-login.php`, `/signin`, `/oauth`.
- **A10 SSRF**: `169.254.169.254`, `metadata.google.internal`, `localhost`, `file://` in `endpoint`.

Aggregates: 404 flood, distinct-endpoint enum, 500 spike, oversized `request_size`.

### Pentest platforms (ARTEX and similar) — not full coverage

**No.** Builtin rules will **not** match every attack [ARTEX](https://github.com/BaaRai/ARTEX) (or Burp/ZAP/Nuclei) can run. ARTEX is an LLM pentest orchestrator whose workers hit the target with **nmap, nuclei (thousands of templates), httpx, katana, ffuf, dalfox, sqlmap, curl**. Nuclei alone is a moving catalog; cloning it into Dark Flare is the wrong goal.

What we **do** add on `web_server` (and reuse on `api_gateway` where UA/path exist):

- **Tool fingerprints** in `user_agent`: `sqlmap`, `nuclei`, `httpx`, `katana`, `ffuf`, `dalfox`, `nmap`, `nikto`, `gobuster`, `feroxbuster`, `zgrab`, `burp`, `zap`, plus ARTEX’s own UA (`ARTEX`, `artex-update-check` / `ARTEX_TARGET_USER_AGENT`).
- **Behaviors those tools produce** even with a bland UA: ffuf-style path enumeration (many distinct endpoints / 404s per IP); sqlmap-style injection strings in `endpoint`; dalfox-style XSS payloads; nuclei CVE paths we already list under A06.

What we **will not** claim: every nuclei template, authenticated Burp crawl, MITM body attacks, or “if ARTEX found it, Dark Flare will too.” Custom/stealth UAs and slow scans still look like normal traffic unless payloads hit A01/A03/A10 signatures.

**Out of scope on this table:** A02 crypto/TLS, A04 insecure design, A08 integrity/CI, A09 logging gaps, true IDOR without user/session.

### `web_application` — app logs + body indicators (never the raw body)

Typical log fields: level, logger, exception, message, path, user, **and often a request body**. Dark Flare still must not persist PII or the full body (same as [`AI_README.md`](../../AI_README.md) metadata-only design; the identify prompt already asks for `body indicators` / `request hash`).

**Extract at parse/sync time, store only derived metadata in `fields`.** The scanner never sees the body. Recommended indicators (cap so we stay under ~15 metadata keys, or nest one JSON object `body`):

- **Shape, not values**: sorted JSON key names + value *types* hashed (`body_schema_hash`); key count; max nesting depth; array length; form/query param count. Same hash for `{email, password}` regardless of the email string.
- **Stats**: `body_bytes`, charset mix (pct encoded / non-ascii / control), Shannon entropy. High entropy + large size ≈ packed/exfil; tiny JSON with huge string field ≈ blob.
- **Token-class counts** (integers, not the matched text): sql_kw, xss_kw, path_trav, ssti, crlf, serialized (`O:`, `rO0`), jndi, jwt-shaped. CRS-style scoring without storing the payload.
- **PII presence bits only**: `pii_email`, `pii_card`, `pii_ssn` as 0/1 after local detectors; never the value.
- **Upload / type mismatch**: `content_type`, magic-byte class (`image`/`pdf`/`elf`/`zip`/`unknown`), declared vs magic mismatch.
- **Encoding tricks**: nested decode rounds (url+base64) as `decode_layers` count.

Do **not** store SHA-256 of the raw body (that is still a unique id for a password or SSN). Schema hash + size/entropy is enough to spot repeats of the *attack shape*.

**Anomaly rules on those indicators** (per `endpoint` baseline after N events):

- New `body_schema_hash` for a previously stable route (unexpected fields / mass assignment A01).
- `json_depth` or param_count z-score vs that route (A03 bulky injection, HTTP parameter pollution).
- `sql_kw` / `xss_kw` / `ssti` / `jndi` > 0 (A03 / A06).
- `decode_layers >= 2` (obfuscation).
- `entropy` high and `body_bytes` outlier (exfil / ransomware-style blob).
- content-type vs magic mismatch (A05 upload bypass).
- `pii_*` on an endpoint that never had PII (data leaking into logs — A09, and a reason to drop the line’s values).

Plus existing app-log rules: stack traces / DEBUG in prod (A05), auth failure bursts (A07), SQL in exception text (A03).

Body-feature code lives in `backend/internal/detect/bodyfeat` and is applied when the extractor maps a field that looks like a body (`body`, `request_body`, `payload`). Builtin `web_application` pack rules only reference indicator field names, so they no-op until metadata includes them. LLM generate is told: propose rules on indicators, never “contains this email/password”.

### `api_gateway` — OWASP API Top 10:2023

Detectable on gateway logs (path, method, status, consumer/key, client_ip):

- **API1 Broken Object Level Authorization**: high 403/404 ratio on `/users/{id}`-style paths from one consumer.
- **API2 Broken Authentication**: missing/invalid key, 401 burst.
- **API4 Unrestricted Resource Consumption**: request-rate by consumer/IP (aggregate).
- **API5 Broken Function Level Authorization**: `PUT`/`DELETE`/`PATCH` on admin or other tenants’ routes.
- **API8 Security Misconfiguration**: debug/swagger/openapi/graphql-ide paths exposed.

If the gateway log includes a body, use the same **indicators** (not raw body) for API3 extra keys / API7 URL-shaped values (`ssrf_kw` count) without storing the URL or object id. API6, API9, API10 stay out of v1.

### `database` — cheat sheet + CIS (log subset)

Postgres/RDS/SQLite logs (user, database, command, error, client):

- Failed auth / brute force (cheat sheet access control, CIS logging of failed logins)
- Privileged DDL: `DROP`, `ALTER ROLE`, `GRANT`, `CREATE USER`
- COPY/dump / `pg_read_file` / `lo_import` (data exfil)
- Superuser or `postgres` from non-local client
- Syntax-error / injection-looking statements if `query` is extracted

Redis: `CONFIG`, `FLUSHALL`, `FLUSHDB`, `DEBUG`, `SLAVEOF`/`REPLICAOF`, `MODULE LOAD`, auth failures.

Base packs are **source files**, not DB rows: [`backend/internal/anomaly_rules/`](../../backend/internal/anomaly_rules/) (`web_server.go`, `web_application.go`, `api_gateway.go`, `database.go`) exporting `For(appType, subtype) []Rule`. LLM extras must not duplicate those names; the generate prompt is given the pack’s names + `framework_id`s.

## LLM-generated extra rules

New prompt [`backend/harness/prompts/rule_generator.txt`](../../backend/harness/prompts/rule_generator.txt), same Groq path as metadata/extractor:

- Placeholders: `{{application_type}}`, `{{metadata_fields}}`, `{{insert_logs}}`, `{{builtin_rules}}` (names + framework ids)
- Instruction: propose only rules that use those field names and the catalog for that type (OWASP Top 10 vs API Top 10 vs DB cheat sheet); output a JSON array of `{name, description, severity, framework, framework_id, spec}`; no prose; skip builtin coverage.
- Sample ≤100 log lines (existing sample store).
- Validate JSON + allowlisted ops + known fields; drop invalid; retry ≤3.

Trigger: `POST /api/v1/applications/:id/rules/generate` and a **Generate rules** button on the app page (after metadata exists).

## Scanner and findings

ClickHouse table `security_findings` in [`deployments/clickhouse/init.sql`](../../deployments/clickhouse/init.sql) + `ensureSchema` in [`backend/internal/analytics/writer.go`](../../backend/internal/analytics/writer.go):

- `finding_id UInt64` (xxHash of `app_id + rule_id + event_id` or aggregate key)
- `ts`, `application_id`, `rule_id`, `rule_name`, `severity`, `source`, `kind`, `event_id`, `evidence` (JSON)

Evaluator in `backend/internal/detect`: compile spec → query `parsed_events` for `application_id` and `[from, to)` (last scan cursor or last sync window). `FINAL` / `LIMIT` per rule (e.g. 1000 matches).

Originally: run after a successful `sync_app`. Later moved off sync onto a dedicated analyse heartbeat ([`analysis_heartbeat_jobs.md`](analysis_heartbeat_jobs.md)).

SQLite `rule_scans` (or columns on `sync_jobs`): `last_rule_scan_at`, `last_scanned_ts` so aggregates do not double-count. Replaced by `analyse_jobs.last_checkpoint`.

## UI

On [`frontend/src/pages/ApplicationDetail.jsx`](../../frontend/src/pages/ApplicationDetail.jsx), a **Detection** panel (later a dedicated page):

- Builtin rules (from code, read-only) vs extra SQLite rules (enable/disable, regenerate)
- Generate additional rules
- Run scan
- Last findings table (from `GET .../findings`)

## Tests

- Pack compile + query builder (no live CH required for match SQL snapshots)
- LLM JSON parse/validate rejects unknown fields and extra ops
- Evaluator integration test with a temp CH if DSN present, otherwise mocked `Sink`/`Query`
- Generate + list API on an app with nginx metadata
