# Investigate window

The detection page already lists rules, open incidents, and the latest findings. Those come from the heartbeat, which only scans events newer than `analyse_jobs.last_checkpoint` ([`backend/internal/detect/window.go`](../../backend/internal/detect/window.go)). An investigation is a named case over a user-chosen `[start, end)`. Its findings and incidents are tagged with that name and stored in their own tables. They never enter `security_findings` or `security_incidents`.

The run does not move the sync or analyse checkpoints, and it does not close quiet incidents.

```mermaid
flowchart TD
  panel[Investigate panel] --> api["POST /investigations"]
  api --> caseRow[SQLite investigations row]
  caseRow --> cover{parsed_events cover the window?}
  cover -->|no| sync[Sync missing range from connector]
  cover -->|yes| scan
  sync --> scan[Scan rules over the whole window]
  scan --> store[investigation_findings and investigation_incidents]
  store --> deep{Deeper scan?}
  deep -->|yes| reread[Re-read lines for attack findings]
  reread --> mask[Mask, truncate only past 20 KB]
  mask --> payloads[event_payloads tagged with the case]
  payloads --> rescan[Body-indicator findings on the same case]
  rescan --> show[Panel lists this case only]
  store --> show
  show --> delete[Delete completed case]
```

## Named case

SQLite table `investigations` (new migration):

- `id`, `application_id`, `name`
- `from_ts`, `to_ts`, `deep` (0/1)
- `status` (`complete` once the scan finishes; `failed` if sync or scan errors)
- `created_at`, `updated_at`
- unique `(application_id, name)`

`POST /api/v1/applications/:id/investigations` body: `name`, `from`, `to`, `deep`. Reject a blank name, an empty or inverted range, a range longer than 7 days, or a duplicate name on that application.

`GET /api/v1/applications/:id/investigations` lists cases (name, window, status, finding and incident counts). `GET .../investigations/:investigationId` returns that case plus its findings and incidents.

## Window coverage and sync

- Coverage is `min(ts)` and `max(ts)` of `parsed_events` for that application inside `[from, to)`, from a new query next to [`EventRange`](../../backend/internal/analytics/writer.go). The window is covered when that count is greater than zero and the stored min/max span the request (1 second slack).
- If a side is missing, call a new `syncer.Runner.RunWindow` for only the uncovered slice. Same parse, extract, body-indicator, and strip path as [`syncer.Run`](../../backend/internal/syncer/syncer.go), including `ReplacingMergeTree` event ids so a re-read does not duplicate rows. Do not write `sync_jobs`.
- Then scan with `Scanner.RunBetween`. It reuses rule `eval` but writes investigation rows instead of calling `AttachIncident` or `InsertFindings`.

ClickHouse `investigation_findings` (in [`deployments/clickhouse/init.sql`](../../deployments/clickhouse/init.sql) and `ensureSchema` in [`backend/internal/analytics/writer.go`](../../backend/internal/analytics/writer.go)):

- same columns as `security_findings`, plus `investigation_id` and `investigation_name`
- `ReplacingMergeTree` ordered by `(application_id, investigation_id, finding_id)`

SQLite `investigation_incidents`:

- `id`, `investigation_id`, `application_id`, `name` (the case name)
- `rule_id`, `rule_name`, `severity`, `kind`, `group_key`
- `first_seen`, `last_seen`, `finding_count`

One incident per `(investigation_id, rule_id, group_key)`. Heartbeat lists keep querying `security_findings` and `security_incidents` only.

## Investigate panel

Add the panel at the top of [`frontend/src/pages/Detection.jsx`](../../frontend/src/pages/Detection.jsx):

- Name, start, and end.
- **Investigate** sends `deep: false`. **Deeper scan** sends `deep: true`.
- A case list. Opening a case shows only that case's findings and incidents (severity, rule, time, evidence), each labeled with the investigation name.
- **Delete** is enabled when `status` is `complete`. It removes the case.

## Deeper scan

Only for this case's findings whose rule `kind` is `match` and severity is `high` or `critical`. Aggregates such as 404 floods are not a single request, so they are skipped.

Raw bodies are removed before insert today ([`bodyfeat.StripBodyFields`](../../backend/internal/detect/bodyfeat/bodyfeat.go)), and `parsed_events` does not keep the original line. The deeper pass re-reads the connector for the finding timestamps, parses again, and keeps lines whose `event_id` is in the attack set.

From the extractor output, take request fields (`body`, `request_body`, `payload`, `post_data`, `json_body`) and response fields (`response_body`, `response`, `resp`). If the log line has neither, record that and skip storage. Do not call the origin.

Before anything is written, mask every request and response. Truncate only when that side is large:

- Mask emails, card numbers, SSNs, JWTs, and `password` / `authorization` / `token` values with placeholders. Extend [`bodyfeat`](../../backend/internal/detect/bodyfeat/bodyfeat.go); never log or store the unmasked text.
- If a masked side is 20 KB or smaller, store it whole and leave the truncated flag at 0.
- If a masked side is over 20 KB, keep the first 20 KB, set that side's truncated flag, and drop the rest.

Store one row per event in ClickHouse `event_payloads` (`investigation_id`, `investigation_name`, `event_id`, `ts`, `application_id`, `request_masked`, `response_masked`, truncated flags), `ReplacingMergeTree` ordered by `(application_id, investigation_id, event_id)`.

Then run body indicators on the masked text and re-evaluate rules that reference `body_*` fields. New findings go into `investigation_findings` for the same case, with evidence noting `deep`. The panel shows the masked request and response under those findings.

## Delete

`DELETE /api/v1/applications/:id/investigations/:investigationId` is allowed only when the case is `complete` or `failed`.

- Delete the SQLite `investigations` row and its `investigation_incidents` (cascade).
- `ALTER TABLE ... DELETE` the matching `investigation_findings` and `event_payloads` rows in ClickHouse.

## Tests

- Coverage: empty range syncs; a range already inside `parsed_events` does not.
- A completed investigation does not insert into `security_findings` or `security_incidents`, and does not change `analyse_jobs`.
- Findings and incidents on the case carry the investigation name.
- Masking replaces an email, card, and JWT. A payload at or under 20 KB is stored in full after masking. A payload over 20 KB is masked, then cut to 20 KB with the truncated flag set. The stored payload does not contain the original values.
- Deeper scan stores a payload only for a high-severity match finding, then emits a body-indicator finding on the same case.
- Delete removes the case, its incidents, and its ClickHouse findings and payloads. Delete of a case that is not finished is rejected.
