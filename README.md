# Dark Flare

![Knights Hospitaller keeping watch over a city, a signal flare in the night sky](assets/banner-watch.jpg)

A SIEM (security information and event management) software.

## Demo

![Dark Flare demo](assets/demo.gif)

The same walkthrough as a video: [demo.mov](assets/demo.mov).

## Run

Create a `.env` file in the repository root. That file is gitignored. Put one provider token in it. The API reads this file when it starts. Docker Compose loads the same file.

Groq is the default when `GPT_OSS_API_KEY` or `GROQ_API_KEY` is set. To use another provider, set `LLM_PROVIDER` to one of `openai`, `cursor`, `grok`, `muse`, `anthropic`, `deepseek`, or `openrouter`. `LLM_MODEL` overrides the model. `LLM_BASE_URL` overrides the endpoint.

```bash
GPT_OSS_API_KEY="your-groq-token"
# LLM_PROVIDER="openai"
# OPENAI_API_KEY="your-openai-token"
```

| Provider | `LLM_PROVIDER` | Token variable | Default model |
| --- | --- | --- | --- |
| Groq | `groq` | `GPT_OSS_API_KEY` or `GROQ_API_KEY` | `openai/gpt-oss-120b` |
| OpenAI | `openai` | `OPENAI_API_KEY` | `gpt-4.1-mini` |
| Cursor | `cursor` | `CURSOR_API_KEY` | `composer-2.5` |
| Grok | `grok` | `XAI_API_KEY` or `GROK_API_KEY` | `grok-3` |
| Muse | `muse` | `MODEL_API_KEY` or `MUSE_API_KEY` | `muse-spark-1.3` |
| Anthropic | `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-4-5` |
| DeepSeek | `deepseek` | `DEEPSEEK_API_KEY` | `deepseek-chat` |
| OpenRouter | `openrouter` | `OPENROUTER_API_KEY` | `openai/gpt-4.1-mini` |

Cursor is called with an OpenAI-style chat request at `https://api.cursor.com/v1/chat/completions`. Set `LLM_BASE_URL` if you use a different chat endpoint. Anthropic uses the Messages API. The other providers use their OpenAI-style chat endpoints. When `LLM_PROVIDER` is empty and several non-Groq tokens are present, the first match in the table above is used. A Groq token still wins in that case, so an existing `.env` keeps using Groq.

From the repository root:

```bash
docker compose -f deployments/docker-compose.yaml up --build
```

`make start watch` runs that stack and rebuilds it when source changes. A backend edit rebuilds and restarts the API, scheduler, and worker. A frontend edit rebuilds and restarts the UI.

Open http://localhost:3000.

To run it on the machine instead, start the API and the UI in two terminals:

```bash
cd backend
go run ./cmd/server
```

```bash
cd frontend
npm install
npm run dev
```

Open http://localhost:5173. The API listens on http://127.0.0.1:8080.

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

### HLD

Logs move through one path, from a connector to findings.

- **Connectors** read a log source: file, Grafana, MCP, Kafka, Postgres, ClickHouse, or SQLite.
- **Parser generator** writes a grammar and a parser for that application's lines.
- **Metadata identifier** chooses the security-relevant fields.
- **Metadata extractor** maps parsed captures onto those fields.
- **Log sync** pulls new lines on a schedule and stores parsed events.
- **Rule engine generator** adds per-application detection rules on top of the built-in packs.
- **Aggregator and analytics** scan parsed events, record findings, and group them into incidents.

Low-level design: [knowledge/design/lld.md](knowledge/design/lld.md).

## License

Commercial Use – No Modification License (CUNM) v1.0. Copyright (c) 2026 Rahul Kumar Roy. See [LICENSE](LICENSE).




