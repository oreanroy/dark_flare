package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/darkflare/backend/internal/analytics"
	"github.com/darkflare/backend/internal/config"
	"github.com/darkflare/backend/internal/detect"
	"github.com/darkflare/backend/internal/pipeline"
	"github.com/darkflare/backend/internal/secret"
	"github.com/darkflare/backend/internal/store"
	"github.com/darkflare/backend/internal/syncer"
	"github.com/hibiken/asynq"
)

func main() {
	role := flag.String("role", "", "beat (scheduler) or worker")
	flag.Parse()

	if *role != "beat" && *role != "worker" {
		log.Fatalf("--role must be beat or worker")
	}

	cfg := config.FromEnv()
	redisOpt, err := pipeline.RedisOpt(cfg.RedisURL)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *role == "beat" {
		runScheduler(ctx, redisOpt)
		return
	}

	st, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(); err != nil {
		log.Fatalf("migrate database: %v", err)
	}
	box, err := secret.Load(cfg.TokenEncryptionKey, cfg.DatabasePath)
	if err != nil {
		log.Fatalf("token encryption: %v", err)
	}
	if err := st.SetBox(box); err != nil {
		log.Fatalf("encrypt stored credentials: %v", err)
	}

	ch, err := analytics.Open(cfg.ClickHouseDSN)
	if err != nil {
		log.Fatalf("clickhouse: %v", err)
	}
	defer ch.Close()

	client := asynq.NewClient(redisOpt)
	defer client.Close()

	h := &pipeline.Handler{
		Store:          st,
		Sync:           &syncer.Runner{Store: st, Sink: ch},
		Detect:         &detect.Scanner{Store: st, CH: ch},
		Enqueue:        pipeline.EnqueueSync(client),
		EnqueueAnalyse: pipeline.EnqueueAnalyse(client),
	}
	runWorker(ctx, redisOpt, h)
}

func runScheduler(ctx context.Context, opt asynq.RedisConnOpt) {
	sched := asynq.NewScheduler(opt, &asynq.SchedulerOpts{})
	if err := pipeline.RegisterSchedules(sched); err != nil {
		log.Fatalf("register schedules: %v", err)
	}
	log.Printf("pipeline beat starting")
	go func() {
		<-ctx.Done()
		sched.Shutdown()
	}()
	if err := sched.Run(); err != nil {
		log.Printf("scheduler stopped: %v", err)
	}
}

func runWorker(ctx context.Context, opt asynq.RedisConnOpt, h *pipeline.Handler) {
	srv := asynq.NewServer(opt, asynq.Config{
		Concurrency:     4,
		ErrorHandler:    h,
		ShutdownTimeout: 30 * time.Second,
	})
	log.Printf("pipeline worker starting")
	go func() {
		<-ctx.Done()
		srv.Shutdown()
	}()
	if err := srv.Run(h.Mux()); err != nil {
		log.Printf("worker stopped: %v", err)
		os.Exit(1)
	}
}
