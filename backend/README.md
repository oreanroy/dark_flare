# Dark Flare backend

Small Gin REST API. SQLite stores applications, parsers, rules, and workflows.

Log connectors live in `backend/connectors`. Each one pulls lines between two timestamp checkpoints:

```go
import (
	"github.com/darkflare/backend/connectors"
	_ "github.com/darkflare/backend/connectors/register"
)

c, err := connectors.Open("file", json.RawMessage(`{"path":"app.log"}`))
recs, err := c.Read(ctx, connectors.Window{From: from, To: to})
```

| Kind | Config |
| --- | --- |
| `file` / `logfile` | `path` or `glob` |
| `kafka` | `brokers`, `topic` |
| `sqlite` | `dsn`, optional `table`, `ts_column`, `line_column` |
| `postgres` | same as sqlite, `$1` placeholders |
| `clickhouse` | same as sqlite |
| `mcp` | `url`, optional `tool` (default `query_logs`), `backend` (`clickhouse` or `postgres`) |

The parse harness lives in `backend/harness`. Generate a grammar and parser:

```bash
cd backend/harness
go run ./agents parse --log ../../assets/samples/apache_logs.txt --app web_server
```

## Run

```bash
cd backend
go run ./cmd/server
```

With Docker (ClickHouse, SQLite volume, API):

```bash
cd deployments
docker compose up --build
```

Listens on `:8080` by default.

| Env | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | HTTP port |
| `DATABASE_PATH` | `./data/darkflare.db` | SQLite file |
| `GIN_MODE` | `debug` | Set `release` in production |

## Endpoints

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/health` | Liveness |
| `GET` | `/api/v1/applications` | List log sources |
| `POST` | `/api/v1/applications` | Create log source |
| `GET` | `/api/v1/applications/:id` | Get one |
| `PUT` | `/api/v1/applications/:id` | Update |
| `DELETE` | `/api/v1/applications/:id` | Delete |
| `GET/POST` | `/api/v1/parsers` | List / create parsers |
| `GET/PUT/DELETE` | `/api/v1/parsers/:id` | Parser by id |
| `GET/POST` | `/api/v1/rules` | List / create detection rules |
| `GET/PUT/DELETE` | `/api/v1/rules/:id` | Rule by id |
| `GET/POST` | `/api/v1/workflows` | List / create workflows |
| `GET/PUT/DELETE` | `/api/v1/workflows/:id` | Workflow by id |

UI (Vite) from `frontend/`:

```bash
cd frontend && npm install && npm run dev
```

Docker Compose also starts the UI on `http://localhost:3000`.

Create an application:

```bash
curl -s -X POST http://localhost:8080/api/v1/applications \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "edge-nginx",
    "type": "web_server",
    "subtype": "nginx",
    "connector": {
      "type": "clickhouse",
      "username": "darkflare",
      "password": "darkflare",
      "api_key": "",
      "log_source": "darkflare.logs",
      "dsn": "clickhouse://clickhouse:9000/darkflare"
    }
  }'
```
