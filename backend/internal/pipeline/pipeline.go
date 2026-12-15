package pipeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
	"github.com/hibiken/asynq"
)

const (
	TaskScanDue         = "pipeline.scan_due_apps"
	TaskSyncApp         = "pipeline.sync_app"
	TaskScanDueAnalysis = "pipeline.scan_due_analysis"
	TaskAnalyseApp      = "pipeline.analyse_app"
	TaskReleaseStale    = "pipeline.release_stale_locks"

	StaleLockAge = 2 * time.Hour
)

type SyncPayload struct {
	ProcessID      string `json:"process_id"`
	ApplicationID  string `json:"application_id"`
	LastCheckpoint string `json:"last_checkpoint"`
}

type EnqueueFunc func(ctx context.Context, job store.ClaimedJob) error

type Handler struct {
	Store          *store.Store
	Sync           *syncer.Runner
	Detect         *detect.Scanner
	Enqueue        EnqueueFunc
	EnqueueAnalyse EnqueueFunc
}

func NewClient(redisURL string) (*asynq.Client, asynq.RedisConnOpt, error) {
	opt, err := RedisOpt(redisURL)
	if err != nil {
		return nil, nil, err
	}
	return asynq.NewClient(opt), opt, nil
}

func RedisOpt(redisURL string) (asynq.RedisConnOpt, error) {
	if redisURL == "" {
		redisURL = "redis://127.0.0.1:6379"
	}
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("REDIS_URL: %w", err)
	}
	return opt, nil
}

func EnqueueSync(client *asynq.Client) EnqueueFunc {
	return enqueueTask(client, TaskSyncApp, "sync", 15*time.Minute)
}

func EnqueueAnalyse(client *asynq.Client) EnqueueFunc {
	return enqueueTask(client, TaskAnalyseApp, "analyse", 10*time.Minute)
}

func enqueueTask(client *asynq.Client, taskType, prefix string, timeout time.Duration) EnqueueFunc {
	return func(ctx context.Context, job store.ClaimedJob) error {
		body, err := json.Marshal(SyncPayload{
			ProcessID:      job.ProcessID,
			ApplicationID:  job.ApplicationID,
			LastCheckpoint: job.Checkpoint.Marshal(),
		})
		if err != nil {
			return err
		}
		_, err = client.EnqueueContext(ctx, asynq.NewTask(taskType, body),
			asynq.TaskID(prefix+":"+job.ProcessID),
			asynq.MaxRetry(3),
			asynq.Timeout(timeout),
		)
		return err
	}
}

func (h *Handler) Mux() *asynq.ServeMux {
	mux := asynq.NewServeMux()
	mux.HandleFunc(TaskScanDue, h.ScanDue)
	mux.HandleFunc(TaskSyncApp, h.SyncApp)
	mux.HandleFunc(TaskScanDueAnalysis, h.ScanDueAnalysis)
	mux.HandleFunc(TaskAnalyseApp, h.AnalyseApp)
	mux.HandleFunc(TaskReleaseStale, h.ReleaseStale)
	return mux
}

func (h *Handler) ScanDue(ctx context.Context, _ *asynq.Task) error {
	claimed, err := h.Store.ClaimDueJobs(time.Now().UTC())
	if err != nil {
		return err
	}
	var first error
	for _, job := range claimed {
		if err := h.Enqueue(ctx, job); err != nil {
			log.Printf("enqueue sync %s: %v", job.ApplicationID, err)
			if relErr := h.Store.ReleaseSyncJob(job.ProcessID); relErr != nil {
				log.Printf("release after enqueue fail %s: %v", job.ProcessID, relErr)
			}
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func (h *Handler) SyncApp(ctx context.Context, t *asynq.Task) error {
	var p SyncPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	held, err := h.Store.JobHeldBy(p.ApplicationID, p.ProcessID)
	if err != nil {
		return err
	}
	if !held {
		log.Printf("skip sync %s: lock not held by %s", p.ApplicationID, p.ProcessID)
		return nil
	}
	_ = h.Store.TouchSyncLock(p.ProcessID, time.Now().UTC())
	res, err := h.Sync.Run(ctx, p.ApplicationID, store.ParseCheckpoint(p.LastCheckpoint))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = h.Store.ReleaseSyncJob(p.ProcessID)
			return nil
		}
		return err
	}
	ok, err := h.Store.CompleteSyncJob(p.ApplicationID, p.ProcessID, res.Checkpoint, time.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		log.Printf("complete skipped for %s (lock moved)", p.ApplicationID)
	}
	return nil
}

func (h *Handler) ScanDueAnalysis(ctx context.Context, _ *asynq.Task) error {
	if h.EnqueueAnalyse == nil {
		return nil
	}
	claimed, err := h.Store.ClaimDueAnalyseJobs(time.Now().UTC())
	if err != nil {
		return err
	}
	var first error
	for _, job := range claimed {
		if err := h.EnqueueAnalyse(ctx, job); err != nil {
			log.Printf("enqueue analyse %s: %v", job.ApplicationID, err)
			if relErr := h.Store.ReleaseAnalyseJob(job.ProcessID); relErr != nil {
				log.Printf("release analyse after enqueue fail %s: %v", job.ProcessID, relErr)
			}
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func (h *Handler) AnalyseApp(ctx context.Context, t *asynq.Task) error {
	var p SyncPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return err
	}
	held, err := h.Store.AnalyseJobHeldBy(p.ApplicationID, p.ProcessID)
	if err != nil {
		return err
	}
	if !held {
		log.Printf("skip analyse %s: lock not held by %s", p.ApplicationID, p.ProcessID)
		return nil
	}
	_ = h.Store.TouchAnalyseLock(p.ProcessID, time.Now().UTC())
	if h.Detect == nil {
		_ = h.Store.FailAnalyseJob(p.ApplicationID, p.ProcessID, "clickhouse is not configured")
		return nil
	}
	res, err := h.Detect.Run(ctx, p.ApplicationID, store.ParseCheckpoint(p.LastCheckpoint))
	if err != nil {
		log.Printf("analyse %s: %v", p.ApplicationID, err)
		_ = h.Store.FailAnalyseJob(p.ApplicationID, p.ProcessID, err.Error())
		return nil
	}
	ok, err := h.Store.CompleteAnalyseJob(p.ApplicationID, p.ProcessID, res.Checkpoint, time.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		log.Printf("analyse complete skipped for %s (lock moved)", p.ApplicationID)
	}
	return nil
}

func (h *Handler) ReleaseStale(_ context.Context, _ *asynq.Task) error {
	n, err := h.Store.ReleaseStaleLocks(StaleLockAge, time.Now().UTC())
	if err != nil {
		return err
	}
	if n > 0 {
		log.Printf("released %d stale sync locks", n)
	}
	an, err := h.Store.ReleaseStaleAnalyseLocks(StaleLockAge, time.Now().UTC())
	if err != nil {
		return err
	}
	if an > 0 {
		log.Printf("released %d stale analyse locks", an)
	}
	return nil
}

func (h *Handler) HandleError(ctx context.Context, task *asynq.Task, err error) {
	if task == nil {
		return
	}
	retried, _ := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	if retried < maxRetry {
		return
	}
	var p SyncPayload
	if uerr := json.Unmarshal(task.Payload(), &p); uerr != nil {
		return
	}
	switch task.Type() {
	case TaskSyncApp:
		log.Printf("sync %s failed after retries: %v", p.ApplicationID, err)
		_ = h.Store.ReleaseSyncJob(p.ProcessID)
	case TaskAnalyseApp:
		log.Printf("analyse %s failed after retries: %v", p.ApplicationID, err)
		_ = h.Store.FailAnalyseJob(p.ApplicationID, p.ProcessID, err.Error())
	}
}

func RegisterSchedules(s *asynq.Scheduler) error {
	if _, err := s.Register("@every 1m", asynq.NewTask(TaskScanDue, nil), asynq.MaxRetry(1), asynq.Unique(2*time.Minute)); err != nil {
		return err
	}
	if _, err := s.Register("@every 2m", asynq.NewTask(TaskScanDueAnalysis, nil), asynq.MaxRetry(1), asynq.Unique(3*time.Minute)); err != nil {
		return err
	}
	if _, err := s.Register("@every 30m", asynq.NewTask(TaskReleaseStale, nil), asynq.MaxRetry(1), asynq.Unique(40*time.Minute)); err != nil {
		return err
	}
	return nil
}
