-- Origin for the first pull. NULL means unbounded (all history), not "now".

ALTER TABLE sync_jobs ADD COLUMN sync_from TEXT;
