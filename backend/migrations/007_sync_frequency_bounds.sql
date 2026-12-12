-- Clamp pull cadence to 5 minutes .. 1 day.

UPDATE sync_jobs SET frequency = 300 WHERE frequency < 300;
UPDATE sync_jobs SET frequency = 86400 WHERE frequency > 86400;
