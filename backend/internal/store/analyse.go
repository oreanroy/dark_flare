package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	MinAnalyseFrequency     = MinSyncFrequency
	MaxAnalyseFrequency     = MaxSyncFrequency
	DefaultAnalyseFrequency = DefaultSyncFrequency
)

// ErrAnalyseFrequency is returned when cadence is outside 5 minutes .. 1 day.
var ErrAnalyseFrequency = ErrSyncFrequency

func ValidateAnalyseFrequency(seconds int) error {
	return ValidateSyncFrequency(seconds)
}

func ClampAnalyseFrequency(seconds int) int {
	return ClampSyncFrequency(seconds)
}

type AnalyseJob struct {
	ID                string
	ApplicationID     string
	LockedTimestamp   *time.Time
	LockedByProcessID string
	Frequency         int
	LastCheckpoint    Checkpoint
	LastRunTimestamp  *time.Time
	LastError         string
}

func (s *Store) EnsureAnalyseJob(appID string) error {
	_, err := s.db.Exec(`
INSERT INTO analyse_jobs (id, application_id, frequency)
SELECT ?, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM analyse_jobs WHERE application_id = ?)`,
		newID(), appID, DefaultAnalyseFrequency, appID,
	)
	return err
}

func (s *Store) GetAnalyseJob(appID string) (AnalyseJob, error) {
	if err := s.EnsureAnalyseJob(appID); err != nil {
		return AnalyseJob{}, err
	}
	row := s.db.QueryRow(`
SELECT id, application_id, locked_timestamp, locked_by_process_id, frequency, last_checkpoint, last_run_timestamp, last_error
FROM analyse_jobs WHERE application_id = ?`, appID)
	return scanAnalyseJob(row)
}

func (s *Store) SetAnalyseFrequency(appID string, seconds int) error {
	if err := ValidateAnalyseFrequency(seconds); err != nil {
		return err
	}
	if err := s.EnsureAnalyseJob(appID); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE analyse_jobs SET frequency = ? WHERE application_id = ?`, seconds, appID)
	return err
}

func (s *Store) AnalyseJobHeldBy(appID, processID string) (bool, error) {
	if appID == "" || processID == "" {
		return false, nil
	}
	var n int
	err := s.db.QueryRow(`
SELECT COUNT(1) FROM analyse_jobs
WHERE application_id = ? AND locked_by_process_id = ?`, appID, processID).Scan(&n)
	return n == 1, err
}

func (s *Store) ClaimDueAnalyseJobs(at time.Time) ([]ClaimedJob, error) {
	at = at.UTC()
	var claimed []ClaimedJob
	err := s.withImmediate(func(conn *sql.Conn) error {
		rows, err := conn.QueryContext(context.Background(), `
SELECT aj.id, aj.application_id, aj.frequency, aj.last_checkpoint, aj.last_run_timestamp
FROM analyse_jobs aj
JOIN applications a ON a.id = aj.application_id
WHERE a.active = 1
  AND IFNULL(aj.locked_by_process_id, '') = ''`)
		if err != nil {
			return err
		}
		type cand struct {
			id, appID, checkpoint, lastRun string
			freq                           int
		}
		var due []cand
		for rows.Next() {
			var c cand
			var ck, last sql.NullString
			if err := rows.Scan(&c.id, &c.appID, &c.freq, &ck, &last); err != nil {
				_ = rows.Close()
				return err
			}
			c.checkpoint = ck.String
			c.lastRun = last.String
			due = append(due, c)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		lockTS := at.Format(time.RFC3339)
		for _, c := range due {
			c.freq = ClampAnalyseFrequency(c.freq)
			if c.lastRun != "" {
				last, err := parseJobTime(c.lastRun)
				if err == nil && !at.After(last.UTC().Add(time.Duration(c.freq)*time.Second)) {
					continue
				}
			}
			job, err := lockAnalyseRow(conn, c.id, c.appID, c.checkpoint, lockTS)
			if err != nil {
				return err
			}
			if job.ProcessID != "" {
				claimed = append(claimed, job)
			}
		}
		return nil
	})
	return claimed, err
}

// ClaimAnalyseNow locks one app for a manual run, ignoring frequency. Empty ProcessID means already locked.
func (s *Store) ClaimAnalyseNow(appID string, at time.Time) (ClaimedJob, error) {
	if err := s.EnsureAnalyseJob(appID); err != nil {
		return ClaimedJob{}, err
	}
	at = at.UTC()
	var out ClaimedJob
	err := s.withImmediate(func(conn *sql.Conn) error {
		row := conn.QueryRowContext(context.Background(), `
SELECT id, last_checkpoint FROM analyse_jobs WHERE application_id = ?`, appID)
		var id string
		var ck sql.NullString
		if err := row.Scan(&id, &ck); err != nil {
			return err
		}
		job, err := lockAnalyseRow(conn, id, appID, ck.String, at.Format(time.RFC3339))
		if err != nil {
			return err
		}
		out = job
		return nil
	})
	return out, err
}

func lockAnalyseRow(conn *sql.Conn, id, appID, checkpoint, lockTS string) (ClaimedJob, error) {
	processID := newID()
	res, err := conn.ExecContext(context.Background(), `
UPDATE analyse_jobs
SET locked_by_process_id = ?, locked_timestamp = ?
WHERE id = ? AND IFNULL(locked_by_process_id, '') = ''`,
		processID, lockTS, id,
	)
	if err != nil {
		return ClaimedJob{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return ClaimedJob{}, err
	}
	if n != 1 {
		return ClaimedJob{}, nil
	}
	return ClaimedJob{
		ProcessID:     processID,
		ApplicationID: appID,
		Checkpoint:    ParseCheckpoint(checkpoint),
	}, nil
}

func (s *Store) CompleteAnalyseJob(appID, processID string, ck Checkpoint, at time.Time) (bool, error) {
	if processID == "" {
		return false, fmt.Errorf("process id is required")
	}
	at = at.UTC()
	var ok bool
	err := s.withImmediate(func(conn *sql.Conn) error {
		var q string
		var args []any
		if ck.Ts.IsZero() {
			q = `
UPDATE analyse_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL,
    last_run_timestamp = ?,
    last_error = NULL
WHERE application_id = ? AND locked_by_process_id = ?`
			args = []any{at.Format(time.RFC3339), appID, processID}
		} else {
			q = `
UPDATE analyse_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL,
    last_checkpoint = ?,
    last_run_timestamp = ?,
    last_error = NULL
WHERE application_id = ? AND locked_by_process_id = ?`
			args = []any{nullIfEmpty(ck.Marshal()), at.Format(time.RFC3339), appID, processID}
		}
		res, err := conn.ExecContext(context.Background(), q, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		ok = n == 1
		return nil
	})
	return ok, err
}

func (s *Store) FailAnalyseJob(appID, processID, errMsg string) error {
	if processID == "" {
		return nil
	}
	return s.withImmediate(func(conn *sql.Conn) error {
		_, err := conn.ExecContext(context.Background(), `
UPDATE analyse_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL,
    last_error = ?
WHERE application_id = ? AND locked_by_process_id = ?`,
			nullIfEmpty(errMsg), appID, processID)
		return err
	})
}

func (s *Store) ReleaseAnalyseJob(processID string) error {
	if processID == "" {
		return nil
	}
	return s.withImmediate(func(conn *sql.Conn) error {
		_, err := conn.ExecContext(context.Background(), `
UPDATE analyse_jobs
SET locked_by_process_id = NULL, locked_timestamp = NULL
WHERE locked_by_process_id = ?`, processID)
		return err
	})
}

func (s *Store) ReleaseStaleAnalyseLocks(olderThan time.Duration, at time.Time) (int64, error) {
	if olderThan <= 0 {
		olderThan = 2 * time.Hour
	}
	at = at.UTC()
	cutoff := at.Add(-olderThan).Format(time.RFC3339)
	var n int64
	err := s.withImmediate(func(conn *sql.Conn) error {
		res, err := conn.ExecContext(context.Background(), `
UPDATE analyse_jobs
SET locked_by_process_id = NULL, locked_timestamp = NULL
WHERE IFNULL(locked_by_process_id, '') != ''
  AND locked_timestamp IS NOT NULL
  AND locked_timestamp < ?`, cutoff)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

func (s *Store) TouchAnalyseLock(processID string, at time.Time) error {
	if processID == "" {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE analyse_jobs SET locked_timestamp = ?
WHERE locked_by_process_id = ?`, at.UTC().Format(time.RFC3339), processID)
	return err
}

func scanAnalyseJob(row scanner) (AnalyseJob, error) {
	var j AnalyseJob
	var lockedTS, lockedBy, ck, last, lastErr sql.NullString
	if err := row.Scan(&j.ID, &j.ApplicationID, &lockedTS, &lockedBy, &j.Frequency, &ck, &last, &lastErr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AnalyseJob{}, err
		}
		return AnalyseJob{}, err
	}
	j.LockedByProcessID = lockedBy.String
	j.LastCheckpoint = ParseCheckpoint(ck.String)
	j.LastError = lastErr.String
	if lockedTS.Valid && lockedTS.String != "" {
		if t, err := parseJobTime(lockedTS.String); err == nil {
			j.LockedTimestamp = &t
		}
	}
	if last.Valid && last.String != "" {
		if t, err := parseJobTime(last.String); err == nil {
			j.LastRunTimestamp = &t
		}
	}
	return j, nil
}

func parseJobTime(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q", raw)
}
