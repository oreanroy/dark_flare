-- Enforce 5 minutes .. 1 day on every write, not only through the API.

UPDATE sync_jobs SET frequency = 300 WHERE frequency < 300;
UPDATE sync_jobs SET frequency = 86400 WHERE frequency > 86400;

DROP TRIGGER IF EXISTS trg_sync_jobs_frequency_insert;
DROP TRIGGER IF EXISTS trg_sync_jobs_frequency_update;

CREATE TRIGGER trg_sync_jobs_frequency_insert
BEFORE INSERT ON sync_jobs
FOR EACH ROW
WHEN NEW.frequency < 300 OR NEW.frequency > 86400
BEGIN
	SELECT RAISE(ABORT, 'frequency must be between 5 minutes and 1 day');
END;

CREATE TRIGGER trg_sync_jobs_frequency_update
BEFORE UPDATE OF frequency ON sync_jobs
FOR EACH ROW
WHEN NEW.frequency < 300 OR NEW.frequency > 86400
BEGIN
	SELECT RAISE(ABORT, 'frequency must be between 5 minutes and 1 day');
END;
