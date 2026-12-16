# Dark Flare

A SIEM (security information and event management) software.

## Demo

![Dark Flare demo](assets/demo.gif)

The same walkthrough as a video: [demo.mov](assets/demo.mov).

## Features

- **Plug data sources**
  - Data pipeline
  - Log database
  - Log panel
- **Monitor various applications**
  - Web application
  - Web server
  - Database
  - Infra
- **Versatile rule configuration**
  - Updated known CVE list
  - Set custom rules
- **LLM-first design**
  - Token optimized
  - LLM agnostic

---  

## Architecture

![Architecture diagram](assets/arch_diagram.png)

[Edit on Excalidraw](https://excalidraw.com/#json=zX0xu6o4uRlZ8raxfT_Pb,_Z15hO5i0XThOC4YQiPdqA)


### LLD
Connectors
Parser generator
Metadata indentifier
Metadata extractor
Log sync
rule engine generator
aggregator + analtiycs

#### DB design

#### tables

- Applications
  - type
  - subtype
  - id
  - name
  - active
  - active_parser_id
  - active grammar_id
  - connector_id
  - metadata_schema_id
  - extractor_id
  - sync_job_id


- Parsers
  - id
  - grammar_id
  - parser (parser code)
  - application_id
  - success_rate
  - parsing_sucessfull (bool)

- Grammar
  - id
  - grammar
  - application_id

- Metadata schema
  - id
  - application_id
  - fields

- Connector
  - id
  - application_id
  - log_source
  - api_key
  - user_name (encrypted)
  - password (encrypted)

- Parser_runs
  - id
  - parser_id
  - sampled_log_lines
  - success

- extractor
  - id
  - application_id
  - extractor_code (code)

- sync_jobs
  - id
  - application_id
  - locked_timestamp
  - locked_by_process_id
  - frequency
  - last_checkpoint
  - last_log_sync_at

- application_rules (extra per-application rules only; base packs live in `backend/internal/anomaly_rules`)
  - id
  - application_id
  - name
  - description
  - severity
  - kind
  - framework
  - framework_id
  - spec (JSON predicates, never raw SQL)
  - enabled
  - created_at
  - updated_at

- analyse_jobs
  - id
  - application_id
  - frequency (5 minutes .. 1 day)
  - last_checkpoint
  - last_run_timestamp
  - locked_timestamp
  - locked_by_process_id
  - last_error

- security_incidents
  - id
  - application_id
  - rule_id
  - rule_name
  - severity
  - kind
  - source
  - group_key
  - status (open | closed)
  - first_seen
  - last_seen
  - finding_count
  - last_evidence

========= Analytics DB =============

parsed_events
  - event_id
  - ts
  - application_id
  - application_type
  - fields (JSON metadata)

security_findings
  - finding_id
  - ts
  - application_id
  - rule_id
  - rule_name
  - severity
  - source (builtin | llm)
  - kind (match | aggregate)
  - event_id
  - group_key
  - incident_id
  - evidence

Base detection packs (in Go under `backend/internal/anomaly_rules`; human-readable catalogs in `anomaly_rules/`):

| Application type | Pack | Catalog file |
| --- | --- | --- |
| `web_server` | `WebServer()` | `anomaly_rules/webserver.txt` |
| `web_application` | `WebApplication()` | `anomaly_rules/webapplication.txt` |
| `api_gateway` | `APIGateway()` | `anomaly_rules/api_gateway.txt` |
| `database` | `Database()` | `anomaly_rules/relational_database.txt` |
| `database` / `redis` | `Redis()` | `anomaly_rules/relational_database.txt` |
| WAF / CRS classes (on `web_server`) | — | `anomaly_rules/waf.txt` |

## License

Commercial Use – No Modification License (CUNM) v1.0. Copyright (c) 2026 Rahul Kumar Roy. See [LICENSE](LICENSE).




