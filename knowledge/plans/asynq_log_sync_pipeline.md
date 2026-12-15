# Async log-sync pipeline (asynq + sync_jobs locks)

**Celery Beat does not run in Go.** Use asynq: `Scheduler` (beat) + `Server` (worker), Redis broker. API stays HTTP-only.

```mermaid
flowchart LR
  subgraph api [API process]
    Gin[Gin REST]
  end
  subgraph pipeline [Pipeline process]
    Beat[asynq Scheduler]
    Worker[asynq Server]
  end
  Redis[(Redis)]
  SQLite[(SQLite sync_jobs)]
  Src[Connectors]
  CH[(ClickHouse)]

  Beat -->|"every 1m enqueue scan_due_apps"| Redis
  Beat -->|"every 30m enqueue release_stale_locks"| Redis
  Worker --> Redis
  scan[scan_due_apps] -->|"SELECT FOR UPDATE semantics then enqueue pull"| SQLite
  scan -->|"enqueue sync_app process_id app_id checkpoint"| Redis
  sync[sync_app] --> Src
  sync --> CH
  sync -->|"clear lock update checkpoint"| SQLite
  hb[release_stale_locks] -->|"unlock locked_timestamp older than 2h"| SQLite
  Gin --> SQLite
```

## Process split

- New [`backend/cmd/pipeline/main.go`](../../backend/cmd/pipeline/main.go): one process starts **both** `asynq.NewScheduler` and `asynq.NewServer`. No Gin.
- Flags `--role=beat|worker|all` (default `all`).
- API never imports asynq server/scheduler.

Compose ([`deployments/docker-compose.yaml`](../../deployments/docker-compose.yaml)): `redis`, `pipeline` (`REDIS_URL`, `DATABASE_PATH`, `CLICKHOUSE_DSN`). Dockerfile also builds `./cmd/pipeline`.

## `sync_jobs` (control-plane lock + schedule)

One row per application. New [`backend/migrations/005_sync.sql`](../../backend/migrations/005_sync.sql) — **not** extra columns on `applications`.

| column | role |
| --- | --- |
| `id` | PK |
| `application_id` | unique FK |
| `locked_timestamp` | when the lock was taken; NULL if unlocked |
| `locked_by_process_id` | lock holder; empty/NULL = free |
| `frequency` | interval in seconds (default 60) |
| `last_checkpoint` | cursor for the next window (RFC3339 / later JSON) |
| `last_log_sync_at` | last **successful** completion |

Insert a `sync_jobs` row when an extractor is first saved (app is actually pullable). Default `frequency = 60`, `last_log_sync_at` and `last_checkpoint` NULL (immediately due).

**Eligible for a pull:**

- `locked_by_process_id` empty / NULL
- `last_log_sync_at` is NULL **or** `last_log_sync_at < now() - frequency`
- application still has connector + parser + extractor

## How a pull job is scheduled

**Beat — `pipeline.scan_due_apps` every 1 minute**

1. Open a write transaction (`BEGIN IMMEDIATE`).
2. Find eligible rows (above).
3. For each row, generate a `process_id` (UUID) and **claim** the lock in the same transaction:
   - set `locked_by_process_id = process_id`, `locked_timestamp = now`
   - only if the row is still unlocked (`WHERE locked_by_process_id IS NULL`)
4. Commit.
5. Enqueue worker task `pipeline.sync_app` with payload:

```json
{ "process_id": "...", "application_id": "...", "last_checkpoint": "..." }
```

Use `asynq.TaskID("sync:"+process_id)` so a retry of the same claim is unique; do **not** key uniqueness only on `application_id` (a later heartbeat-released run must be allowed).

If Redis enqueue fails after a successful claim: **release that `process_id` immediately** so the next 1-minute scan can retry. Do not wait 2 hours for heartbeat.

**SQLite has no `SELECT FOR UPDATE`.** Control plane is SQLite + WAL + `MaxOpenConns(1)` ([`store.go`](../../backend/internal/store/store.go)). Same semantics:

- wrap claim / complete / stale-release in `BEGIN IMMEDIATE`
- mutate with `UPDATE ... WHERE` the lock condition (`rows affected == 1` means the claim won)
- use `RETURNING` (SQLite 3.35+) to read `application_id` + `last_checkpoint` after a successful claim

That is the SQLite equivalent of `SELECT FOR UPDATE` + update. Do not switch the control plane to Postgres in this slice.

**Worker — `pipeline.sync_app`**

1. If the row is no longer locked by this `process_id`, **skip** (heartbeat released or another claim won).
2. Load app, connector, grammar, extractor.
3. Read `connectors.Window{From: last_checkpoint, To: now}` via [`internal/ingest`](../../backend/internal/ingest/ingest.go) / [`connectors.Read`](../../backend/connectors/stream.go) — **no** empty-window file-head sample fallback.
4. `parsergen.Match` then extractor `Apply`.
5. Batch-insert ClickHouse `parsed_events` with `event_id` (xxHash64 of app + ts + `Record.Line`), `ts`, `application_id`, `application_type`, `fields` JSON.
6. **Complete** in a write transaction, only if still owner:

```sql
UPDATE sync_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL,
    last_checkpoint = ?,
    last_log_sync_at = ?
WHERE application_id = ?
  AND locked_by_process_id = ?
```

If `rows affected == 0`, do not overwrite another job’s checkpoint.

On handler failure (after retries exhausted): still **release the lock** without advancing `last_log_sync_at` / `last_checkpoint`, so the next minute’s scan can reschedule. Cap lines per job (5k–20k); leave remainder for the next interval. Missing parser/extractor: release lock, do not crash the worker.

## Stale-lock heartbeat

**Beat — `pipeline.release_stale_locks` every 30 minutes**

In a write transaction, unlock jobs held too long:

```sql
UPDATE sync_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL
WHERE locked_by_process_id IS NOT NULL
  AND locked_timestamp < datetime('now', '-2 hours')
```

Does **not** change `last_checkpoint` / `last_log_sync_at`. Next 1-minute scan will enqueue a new pull with a new `process_id`.

## Pipeline packages

- [`backend/internal/pipeline`](../../backend/internal/pipeline): task names, payloads, mux, scheduler (`@every 1m` scan, `@every 30m` heartbeat), Redis from `REDIS_URL`
- [`backend/internal/syncer`](../../backend/internal/syncer): pull function (connector → parse → extract → ClickHouse). Unit-testable without Redis
- [`backend/internal/analytics`](../../backend/internal/analytics): ClickHouse insert via `CLICKHOUSE_DSN`

Store helpers: `EnsureSyncJob`, `ClaimDueJobs`, `CompleteSyncJob(processID, checkpoint)`, `ReleaseSyncJob(processID)`, `ReleaseStaleLocks(olderThan)`.

Config: `RedisURL`, `ClickHouseDSN` on [`internal/config`](../../backend/internal/config/config.go).

## Checkpoints

[`Window` is `[From, To)`](../../backend/connectors/stream.go) with **inclusive** `From`. Many log lines share a second (nginx). Storing only `max(ts)` would re-ingest every line with that timestamp on the next pull.

`last_checkpoint` is JSON, not a lone RFC3339:

```json
{ "ts": "<max record ts>", "offset": "<last record offset>" }
```

Next pull: include `ts > checkpoint.ts`, **or** `ts == checkpoint.ts && offset > checkpoint.offset`. File/Kafka already have `Record.Offset`. If offset is 0, fall back to `ts` only (SQL/MCP). Historical file samples (2015 nginx) sync once then idle.

## Simple counter: stable `event_id` (lock schedules, CH dedups)

Do not try to make the SQLite lock exactly-once. Keep **at-least-once pulls**; make **inserts idempotent**.

```mermaid
flowchart LR
  pull[Pull window]
  hash["event_id = xxHash64(app_id, ts, Record.Line)"]
  ch[ReplacingMergeTree]
  ckpt[Advance checkpoint if still owner]
  pull --> hash --> ch --> ckpt
```

**`Record.Line` is the original log text from the connector** ([`connectors.Record.Line`](../../backend/connectors/stream.go)) — the string as it arrived from file/Kafka/SQL, before parser or extractor. Do **not** hash `fields` JSON (extractor output changes if mapping changes and would miss duplicates).

Change [`deployments/clickhouse/init.sql`](../../deployments/clickhouse/init.sql) `parsed_events`:

```sql
event_id UInt64,
ts DateTime64(3),
application_id LowCardinality(String),
application_type LowCardinality(String),
fields String
ENGINE = ReplacingMergeTree
ORDER BY (application_id, ts, event_id)
```

`event_id = xxHash64(application_id + "\n" + ts RFC3339Nano + "\n" + record.Line)` via `github.com/cespare/xxhash/v2` (already in the module graph). Not SHA-256; this is only a dedup key, not a security hash. Same source line replayed by a retry or overlapping worker is the same `UInt64`; ClickHouse keeps one row (`SELECT ... FINAL` when reading).

Table is unused for pipeline writes today. Update `init.sql`; existing local compose volumes recreate `parsed_events` (or `docker compose down -v` on a throwaway DB).

Optional extra (cheap): while `sync_app` runs, bump `locked_timestamp` every few minutes (`WHERE locked_by_process_id = process_id`) so a live job is not stolen at 2h. Dedup still covers the steal if the bump is missed.

**Lock still required for:** one active schedule per app, cursor moved only by the owner, enqueue-fail unlock, skip if `process_id` mismatch, checkpoint `(ts, offset)`.

**CH hash covers:** insert-then-crash retry, heartbeat overlapping a live worker, same-second lines if offset is missing. 64-bit collisions are acceptable here (would also need the same `application_id` and `ts`).

## Out of this slice

- API/UI for sync status / editing `frequency`
- Per-field ClickHouse columns
- Workers inside Gin
- Postgres / literal `SELECT FOR UPDATE` (SQLite claim `UPDATE` is the lock)
