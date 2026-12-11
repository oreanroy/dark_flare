# Dark Flare

An opensource SIEM (security information and event management) software.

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

[Edit on Excalidraw](https://excalidraw.com/#json=a_JG9EfLqXnQc6BLvGL6N,Po5s1fIIPrzLuIkAtmHIng)


### LLD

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
  - application_type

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
  - succes


========= Analytics DB =============

metadata_base_event

application_id
metata_fields..




