# Analysis heartbeat and incident model

Detection moves off the sync worker. Log sync only writes `parsed_events`. A second beat, every **2 minutes**, claims **due** analysis jobs (customer frequency 5m–1d) and runs the rule engine **from the last checkpoint**. Analyse uses a **separate lock on `analyse_jobs`**; the locking *design* matches sync, the lock itself is not shared.

```mermaid
flowchart LR
  beat["beat every 2m"] --> claim["claim due analyse_jobs plus lock"]
  claim --> worker["worker analyse_app"]
  worker --> window["scan parsed_events from last_checkpoint"]
  window --> findings["CH security_findings"]
  findings --> incidents["SQLite security_incidents upsert"]
  worker --> complete["complete: checkpoint plus unlock"]
```

## Customer frequency (5 minutes to 1 day)

Same bounds as log sync (`ValidateSyncFrequency` in `backend/internal/store/sync.go`: 300–86400 seconds).

- Default **300s**. SQLite BEFORE INSERT/UPDATE triggers abort outside the range (copy `backend/migrations/008_sync_frequency_triggers.sql`).
- Customer sets it on the detection page (minutes input, min 5 / max 1440), persisted via `PUT /applications/:id/analyse` `{ frequency }`.
- Beat registers `pipeline.scan_due_analysis` at `@every 2m` (asynq Unique ~3m so overlapping ticks collapse). An app is only claimed when `last_run_timestamp + frequency <= now` (or never run). A 1-day frequency is checked every 2m but runs once a day. The 2-minute tick is only the due-check; it is not the customer analyse cadence.

## Lock (same *design* as sync, own row)

`sync_jobs` and `analyse_jobs` each have their own `locked_by_process_id` / `locked_timestamp`. A running log sync does **not** block analysis, and the reverse is also true. Two analyse workers still cannot scan the same app at once.

Implement `ClaimDueAnalyseJobs`, `CompleteAnalyseJob`, `ReleaseAnalyseJob`, `TouchAnalyseLock`, `AnalyseJobHeldBy` by copying the algorithm in `backend/internal/store/sync.go` — new process ids, updates only `analyse_jobs`:

1. Beat lists due `analyse_jobs`, then `UPDATE analyse_jobs SET locked_by_process_id, locked_timestamp WHERE id = ? AND IFNULL(locked_by_process_id,'') = ''`. `RowsAffected != 1` → skip.
2. Enqueue `pipeline.analyse_app` with `{ process_id, application_id, last_checkpoint }`.
3. Worker `AnalyseJobHeldBy` before work; skip if that analyse lock moved. `TouchAnalyseLock` while running.
4. `CompleteAnalyseJob` only if this analyse `process_id` still holds the row: write `last_checkpoint`, `last_run_timestamp`, clear the analyse lock. If it moved, do not advance the checkpoint.
5. On enqueue/run failure: `ReleaseAnalyseJob(process_id)` (clears only `analyse_jobs`).
6. Stale sweep: separate `UPDATE analyse_jobs … locked_timestamp < now-2h` (the existing sync stale task can call both updates; it must not reuse sync process ids or the `sync_jobs` WHERE clause).

Manual `POST /applications/:id/rules/scan` claims the **analyse** lock (or no-ops if another analyse worker already holds it). It never takes or checks the sync lock.

## What each run looks at (from last checkpoint)

Every rule — match and aggregate — uses the same event-time window:

`[last_checkpoint, max_event_ts)`

- First run (`last_checkpoint` empty): full `EventRange` for that app.
- After success: `last_checkpoint = max_event_ts` (exclusive start of the next run). Same-timestamp lines already in the previous max are not re-scanned.
- No overlapping 1h relook. Relook would ignore the checkpoint; the customer cadence *is* the window size (5m job sees ~5m of new events; 1d job sees up to a day).

Event time, not wall clock: historical nginx pulls still analyse `[checkpoint, max_ts)` of `parsed_events`.

Match `finding_id` stays `(app, rule, event_id)`. Aggregate `finding_id` is `(app, rule, group, checkpoint_from)` so a retry of the same claimed window dedupes in ClickHouse.

## When an anomaly is found

1. **Always insert a finding** into ClickHouse `security_findings` (immutable evidence, same table as today).
2. **Upsert an incident** in SQLite:
   - Key: `(application_id, rule_id, group_key)` while `status = open`.
   - `group_key` = aggregate `group_by` value; for match rules use `client_ip` (or `src_ip` / `user`) from the event fields; if none, one incident per finding.
   - If an open incident exists and `last_seen` is within **1h of this finding’s event ts**: same campaign — bump `finding_count`, `last_seen`, evidence snippet.
   - If none, or the last one closed: **open a new incident**.
3. After the run, **close** incidents whose `last_seen` is more than 1h behind this run’s `max_event_ts` (quiet in event time, not wall clock).

A 3-hour brute force is **many findings, one open incident**. A second wave after 2 hours of quiet is a **new** incident.

## 5-minute jobs do not open a new campaign each run

The job interval is only how often we *look*. Campaign length is stored on the incident row, not on the job.

```mermaid
sequenceDiagram
  participant Beat
  participant Analyser
  participant Findings
  participant Incidents
  Beat->>Analyser: t0 due
  Analyser->>Findings: insert finding F0
  Analyser->>Incidents: no open row for app+rule+IP, INSERT I1
  Beat->>Analyser: t0+5m due
  Analyser->>Findings: insert finding F1
  Analyser->>Incidents: open I1 last_seen within 1h, UPDATE last_seen
  Beat->>Analyser: t0+60m due
  Analyser->>Findings: insert finding F12
  Analyser->>Incidents: still I1, last_seen=t0+60m, first_seen=t0
```

Lookup on every run:

```
SELECT * FROM security_incidents
WHERE application_id = ? AND rule_id = ? AND group_key = ? AND status = 'open'
```

- Hit and `finding.ts - last_seen <= 1h` → **same campaign**. Update `last_seen`, `finding_count`. Do not insert a new incident.
- Miss, or last open row already closed → **new campaign**.
- After the run, close rows where `max_event_ts - last_seen > 1h`.

What the dashboard shows as “the incident” is `I1` spanning `first_seen` → `last_seen`. Checkpoint windows only emit **findings**; the incident row is the campaign.

## Long campaigns vs checkpoint windows

Each job only sees **new events since the last checkpoint**. A 1-hour campaign at 5-minute frequency is 12 windows. Those windows are **one campaign** because of the incident upsert, not because we re-query the last hour.

- **Match** (SQLi, LFI, large request): every new matching line in this checkpoint window is a finding; they attach to the same open incident. Nothing is missed.
- **Aggregate** (`count() >= 20` in this window): the window is as wide as the gap since last checkpoint (≈ customer frequency). A 5-minute job can miss a *slow* burst that never hits 20 in any single slice; a 1-hour or 1-day frequency sees the whole period in one query. Raising frequency is how the customer trades delay for a wider aggregate window.
- Incident quiet close (1h in **event time**) is what splits campaigns, not the job interval.

## Data model

Replace `rule_scans` (`backend/migrations/009_application_rules.sql`) with `analyse_jobs` (migration 010). Copy any existing `last_scanned_ts` over.

**SQLite `analyse_jobs`** (control plane, mirrors `sync_jobs`):

- `id`
- `application_id` (unique)
- `frequency` (seconds, default 300, CHECK/trigger 300–86400)
- `last_checkpoint` (event-time cursor; JSON `{ts}` like sync, exclusive start of next run)
- `last_run_timestamp` (wall clock when the job completed)
- `locked_timestamp`, `locked_by_process_id`
- `last_error` (optional, for the detection page)

Ensure a row when an application is created. Changing frequency does **not** reset `last_checkpoint`.

**SQLite `security_incidents`**:

- `id`
- `application_id`, `rule_id`, `rule_name`, `severity`, `kind`, `source`
- `group_key` (actor)
- `status` (`open` / `closed`)
- `first_seen`, `last_seen` (event time)
- `finding_count`
- `last_evidence`
- `created_at`, `updated_at`

Index `(application_id, status, last_seen)`. Partial unique on open `(application_id, rule_id, group_key)` so two workers cannot open two live campaigns for the same actor/rule.

**ClickHouse `security_findings`** (analytics DB; one immutable row per fire). Existing table in `backend/internal/analytics/writer.go` / `deployments/clickhouse/init.sql`; add `incident_id` and `group_key`. `ALTER` in writer Ensure + init.sql. Old rows keep empty `incident_id` (no backfill).

- `finding_id` UInt64 — xxHash of identity below; `ReplacingMergeTree` key so retries/relooks collapse
- `ts` DateTime64(3) — event time of the match, or first event in the aggregate window
- `application_id`
- `rule_id`, `rule_name`
- `severity` (`low` / `medium` / `high`)
- `source` (`builtin` / `llm`)
- `kind` (`match` / `aggregate`)
- `event_id` UInt64 — matched `parsed_events.event_id`; `0` for aggregates
- `group_key` — actor (`client_ip` / spec `group_by` value); empty if unknown
- `incident_id` — SQLite `security_incidents.id` this fire was stitched into
- `evidence` String — clipped JSON (match: event fields; aggregate: `{group, count}`)

Identity (do not change `finding_id` across runs of the same fire):

- Match: hash(`application_id`, `rule_id`, `event_id`)
- Aggregate: hash(`application_id`, `rule_id`, `group_key`, `last_checkpoint.ts`)

```mermaid
erDiagram
  analyse_jobs ||--|| applications : application_id
  security_incidents }o--|| applications : application_id
  security_findings }o--|| security_incidents : incident_id
  security_findings }o--o| parsed_events : event_id
  analyse_jobs {
    string id
    string application_id
    int frequency
    string last_checkpoint
    string last_run_timestamp
    string locked_by_process_id
    string locked_timestamp
    string last_error
  }
  security_incidents {
    string id
    string application_id
    string rule_id
    string group_key
    string status
    datetime first_seen
    datetime last_seen
    int finding_count
  }
  security_findings {
    uint64 finding_id
    datetime ts
    string application_id
    string rule_id
    string kind
    uint64 event_id
    string group_key
    string incident_id
    string evidence
  }
```

Update README analytics tables to match. Dashboard: incidents first; `GET .../findings?incident_id=` lists this model.

## API / UI

- `GET /applications/:id/analyse` and `PUT /applications/:id/analyse` `{ frequency }` — validate 300–86400 like log sync.
- Detection page: frequency control (5 minutes–1 day), lock/last-run/checkpoint/error status, **open incidents** as the primary list, findings drill-down (`GET .../findings?incident_id=`).
- `POST /applications/:id/rules/scan` claims the analyse lock and runs one window from the current checkpoint.

## Tests

- Frequency reject `<300` and `>86400`; triggers abort bad SQL updates.
- Claim/lock on `analyse_jobs` only: not due yet → empty; due → one winner; second analyse claim skipped; complete without matching process_id does not advance checkpoint; stale analyse lock released. Holding a `sync_jobs` lock does not block analyse claim.
- Second run with the same events and advanced checkpoint → 0 new match findings.
- Twelve successive checkpoint windows, same IP/rule, gaps under 1h → one open incident.
- Two fires 30m apart → one incident; 2h gap → second incident.
- Quiet close after `max_ts − last_seen > 1h`.
- `go test ./...`
