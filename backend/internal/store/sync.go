package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/darkflare/backend/connectors"
)

const (
	MinSyncFrequency     = 5 * 60
	MaxSyncFrequency     = 24 * 60 * 60
	DefaultSyncFrequency = MinSyncFrequency
)

// ErrSyncFrequency is returned when cadence is outside 5 minutes .. 1 day.
var ErrSyncFrequency = errors.New("frequency must be between 5 minutes and 1 day")

func ValidateSyncFrequency(seconds int) error {
	if seconds < MinSyncFrequency || seconds > MaxSyncFrequency {
		return ErrSyncFrequency
	}
	return nil
}

func ClampSyncFrequency(seconds int) int {
	if seconds < MinSyncFrequency {
		return MinSyncFrequency
	}
	if seconds > MaxSyncFrequency {
		return MaxSyncFrequency
	}
	return seconds
}

// Checkpoint is the exclusive-enough cursor for the next pull.
// Offset is the connector record offset at Ts (file line, kafka offset). Zero means time-only.
type Checkpoint struct {
	Ts     time.Time `json:"ts"`
	Offset int64     `json:"offset"`
}

func ParseCheckpoint(raw string) Checkpoint {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Checkpoint{}
	}
	var ck Checkpoint
	if err := json.Unmarshal([]byte(raw), &ck); err != nil {
		if ts, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return Checkpoint{Ts: ts.UTC()}
		}
		if ts, err := time.Parse(time.RFC3339, raw); err == nil {
			return Checkpoint{Ts: ts.UTC()}
		}
		return Checkpoint{}
	}
	ck.Ts = ck.Ts.UTC()
	return ck
}

func (c Checkpoint) Marshal() string {
	if c.Ts.IsZero() && c.Offset == 0 {
		return ""
	}
	b, err := json.Marshal(Checkpoint{Ts: c.Ts.UTC(), Offset: c.Offset})
	if err != nil {
		return ""
	}
	return string(b)
}

// AfterCheckpoint is true if rec should be ingested given the last completed cursor.
// Same-second lines with a stored offset are skipped until Offset is greater.
// With no offset, equal timestamps are treated as already seen.
func AfterCheckpoint(rec connectors.Record, ck Checkpoint) bool {
	if ck.Ts.IsZero() {
		return true
	}
	ts := rec.Timestamp.UTC()
	if ts.After(ck.Ts) {
		return true
	}
	if ts.Before(ck.Ts) {
		return false
	}
	if ck.Offset == 0 {
		return false
	}
	return rec.Offset > ck.Offset
}

type SyncJob struct {
	ID                string
	ApplicationID     string
	LockedTimestamp   *time.Time
	LockedByProcessID string
	Frequency         int
	SyncFrom          *time.Time
	LastCheckpoint    Checkpoint
	LastLogSyncAt     *time.Time
}

type ClaimedJob struct {
	ProcessID     string
	ApplicationID string
	Checkpoint    Checkpoint
}

func (s *Store) EnsureSyncJob(appID string) error {
	_, err := s.db.Exec(`
INSERT INTO sync_jobs (id, application_id, frequency)
SELECT ?, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM sync_jobs WHERE application_id = ?)`,
		newID(), appID, DefaultSyncFrequency, appID,
	)
	return err
}

func (s *Store) GetSyncJob(appID string) (SyncJob, error) {
	row := s.db.QueryRow(`
SELECT id, application_id, locked_timestamp, locked_by_process_id, frequency, last_checkpoint, last_log_sync_at, sync_from
FROM sync_jobs WHERE application_id = ?`, appID)
	return scanSyncJob(row)
}

// SetSyncOrigin sets the first-pull start time. A nil from means all history.
// The cursor is cleared so the next job starts at that origin.
func (s *Store) SetSyncOrigin(appID string, from *time.Time) error {
	if err := s.EnsureSyncJob(appID); err != nil {
		return err
	}
	var v any
	if from != nil && !from.IsZero() {
		v = from.UTC().Format(time.RFC3339Nano)
	}
	_, err := s.db.Exec(`
UPDATE sync_jobs
SET sync_from = ?, last_checkpoint = NULL, last_log_sync_at = NULL
WHERE application_id = ?`, v, appID)
	return err
}

func (s *Store) SetSyncFrequency(appID string, seconds int) error {
	if err := ValidateSyncFrequency(seconds); err != nil {
		return err
	}
	if err := s.EnsureSyncJob(appID); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE sync_jobs SET frequency = ? WHERE application_id = ?`, seconds, appID)
	return err
}

func sameSyncFrom(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.UTC().Truncate(time.Second).Equal(b.UTC().Truncate(time.Second))
}

// SaveSyncSettings updates origin and/or frequency. Origin changes reset the cursor.
func (s *Store) SaveSyncSettings(appID string, from *time.Time, frequency int) error {
	if err := s.EnsureSyncJob(appID); err != nil {
		return err
	}
	job, err := s.GetSyncJob(appID)
	if err != nil {
		return err
	}
	if frequency > 0 {
		if err := ValidateSyncFrequency(frequency); err != nil {
			return err
		}
		if frequency != job.Frequency {
			if err := s.SetSyncFrequency(appID, frequency); err != nil {
				return err
			}
		}
	}
	if !sameSyncFrom(job.SyncFrom, from) {
		if err := s.SetSyncOrigin(appID, from); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) JobHeldBy(appID, processID string) (bool, error) {
	if appID == "" || processID == "" {
		return false, nil
	}
	var n int
	err := s.db.QueryRow(`
SELECT COUNT(1) FROM sync_jobs
WHERE application_id = ? AND locked_by_process_id = ?`, appID, processID).Scan(&n)
	return n == 1, err
}

func (s *Store) ClaimDueJobs(at time.Time) ([]ClaimedJob, error) {
	at = at.UTC()
	var claimed []ClaimedJob
	err := s.withImmediate(func(conn *sql.Conn) error {
		rows, err := conn.QueryContext(context.Background(), `
SELECT sj.id, sj.application_id, sj.frequency, sj.last_checkpoint, sj.last_log_sync_at
FROM sync_jobs sj
JOIN applications a ON a.id = sj.application_id
WHERE a.active = 1
  AND IFNULL(a.connector_id, '') != ''
  AND IFNULL(a.active_parser_id, '') != ''
  AND IFNULL(a.active_grammar_id, '') != ''
  AND IFNULL(a.extractor_id, '') != ''
  AND IFNULL(sj.locked_by_process_id, '') = ''`)
		if err != nil {
			return err
		}
		type cand struct {
			id, appID, checkpoint, lastSync string
			freq                            int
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
			c.lastSync = last.String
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
			c.freq = ClampSyncFrequency(c.freq)
			if c.lastSync != "" {
				last, err := time.Parse(time.RFC3339, c.lastSync)
				if err != nil {
					last, err = time.Parse(time.RFC3339Nano, c.lastSync)
				}
				if err == nil && !at.After(last.UTC().Add(time.Duration(c.freq)*time.Second)) {
					continue
				}
			}
			processID := newID()
			res, err := conn.ExecContext(context.Background(), `
UPDATE sync_jobs
SET locked_by_process_id = ?, locked_timestamp = ?
WHERE id = ? AND IFNULL(locked_by_process_id, '') = ''`,
				processID, lockTS, c.id,
			)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				continue
			}
			ck := ParseCheckpoint(c.checkpoint)
			claimed = append(claimed, ClaimedJob{
				ProcessID:     processID,
				ApplicationID: c.appID,
				Checkpoint:    ck,
			})
		}
		return nil
	})
	return claimed, err
}

func (s *Store) CompleteSyncJob(appID, processID string, ck Checkpoint, at time.Time) (bool, error) {
	if processID == "" {
		return false, fmt.Errorf("process id is required")
	}
	at = at.UTC()
	var ok bool
	err := s.withImmediate(func(conn *sql.Conn) error {
		res, err := conn.ExecContext(context.Background(), `
UPDATE sync_jobs
SET locked_by_process_id = NULL,
    locked_timestamp = NULL,
    last_checkpoint = ?,
    last_log_sync_at = ?
WHERE application_id = ? AND locked_by_process_id = ?`,
			nullIfEmpty(ck.Marshal()), at.Format(time.RFC3339), appID, processID,
		)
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

func (s *Store) ReleaseSyncJob(processID string) error {
	if processID == "" {
		return nil
	}
	return s.withImmediate(func(conn *sql.Conn) error {
		_, err := conn.ExecContext(context.Background(), `
UPDATE sync_jobs
SET locked_by_process_id = NULL, locked_timestamp = NULL
WHERE locked_by_process_id = ?`, processID)
		return err
	})
}

func (s *Store) ReleaseStaleLocks(olderThan time.Duration, at time.Time) (int64, error) {
	if olderThan <= 0 {
		olderThan = 2 * time.Hour
	}
	at = at.UTC()
	cutoff := at.Add(-olderThan).Format(time.RFC3339)
	var n int64
	err := s.withImmediate(func(conn *sql.Conn) error {
		res, err := conn.ExecContext(context.Background(), `
UPDATE sync_jobs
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

func (s *Store) TouchSyncLock(processID string, at time.Time) error {
	if processID == "" {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE sync_jobs SET locked_timestamp = ?
WHERE locked_by_process_id = ?`, at.UTC().Format(time.RFC3339), processID)
	return err
}

func (s *Store) withImmediate(fn func(*sql.Conn) error) error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

func scanSyncJob(row scanner) (SyncJob, error) {
	var j SyncJob
	var lockedTS, lockedBy, ck, last, origin sql.NullString
	if err := row.Scan(&j.ID, &j.ApplicationID, &lockedTS, &lockedBy, &j.Frequency, &ck, &last, &origin); err != nil {
		return SyncJob{}, err
	}
	j.LockedByProcessID = lockedBy.String
	j.LastCheckpoint = ParseCheckpoint(ck.String)
	if lockedTS.Valid && lockedTS.String != "" {
		if t, err := time.Parse(time.RFC3339, lockedTS.String); err == nil {
			j.LockedTimestamp = &t
		}
	}
	if last.Valid && last.String != "" {
		if t, err := time.Parse(time.RFC3339, last.String); err == nil {
			j.LastLogSyncAt = &t
		}
	}
	if origin.Valid && origin.String != "" {
		if t, err := time.Parse(time.RFC3339Nano, origin.String); err == nil {
			j.SyncFrom = &t
		} else if t, err := time.Parse(time.RFC3339, origin.String); err == nil {
			j.SyncFrom = &t
		}
	}
	return j, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
