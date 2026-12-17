// Package main runs the Qafia background worker process.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/ai"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

func main() {
	logger := platform.NewLogger(os.Stdout)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Getenv, logger); err != nil {
		logger.Error("worker process failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string, logger *slog.Logger) error {
	cfg, err := platform.LoadWorkerConfig(getenv)
	if err != nil {
		return fmt.Errorf("load worker config: %w", err)
	}

	mailer, err := platform.NewEmailSender(cfg)
	if err != nil {
		return fmt.Errorf("init email sender: %w", err)
	}

	bootCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	pool, err := platform.NewDBPool(bootCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	s3Client, err := platform.NewS3Client(bootCtx, cfg)
	if err != nil {
		return fmt.Errorf("init s3 client: %w", err)
	}

	redisClient, err := platform.NewRedisClient(bootCtx, cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() {
		_ = redisClient.Close()
	}()

	redisOpt, err := asynq.ParseRedisURI(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("parse redis uri: %w", err)
	}

	queries := db.New(pool)
	orphanCleaner := users.NewOrphanMediaCleaner(queries, s3Client, logger)
	trendingRefresher := discovery.NewTrendingRefresher(queries, redisClient, logger)
	notificationsCleaner := notifications.NewRetentionCleaner(queries)
	sseBroker := platform.NewSSEBroker(redisClient, logger)
	notifSvc := notifications.NewService(queries, redisClient, sseBroker, cfg.S3PublicBaseURL, logger)
	aiProvider := ai.NewGeminiProvider(cfg.GeminiAPIKey, cfg.GeminiModel)
	aiWorker := ai.NewWorker(pool, queries, aiProvider, sseBroker, notifSvc, logger)

	srv := asynq.NewServer(redisOpt, asynq.Config{
		Concurrency:    10,
		RetryDelayFunc: platform.WorkerRetryDelay,
	})
	mux := platform.NewWorkerMuxWithHandlers(
		cfg.AppBaseURL,
		mailer,
		s3Client,
		platform.WorkerHandlers{
			OrphanMediaCleaner:   orphanCleaner,
			TrendingRefresher:    trendingRefresher.RefreshAll,
			NotificationsCleaner: notificationsCleaner,
			AIAnalysisHandler:    aiWorker.HandleAnalysisTask,
			AIGenerateHandler:    aiWorker.HandleGenerateTask,
		},
		logger,
	)

	scheduler := asynq.NewScheduler(redisOpt, &asynq.SchedulerOpts{
		Location: time.UTC,
	})
	if _, err := scheduler.Register(
		"0 3 * * *",
		asynq.NewTask(platform.TaskTypeMediaCleanupOrphans, nil),
		asynq.MaxRetry(3),
		asynq.Timeout(5*time.Minute),
	); err != nil {
		return fmt.Errorf("register orphan media cleanup cron: %w", err)
	}
	if _, err := scheduler.Register(
		"*/15 * * * *",
		asynq.NewTask(platform.TaskTypeDiscoveryRefreshTrending, nil),
		asynq.MaxRetry(3),
		asynq.Timeout(2*time.Minute),
	); err != nil {
		return fmt.Errorf("register discovery trending refresh cron: %w", err)
	}
	if _, err := scheduler.Register(
		"30 3 * * *",
		asynq.NewTask(platform.TaskTypeNotificationsCleanup, nil),
		asynq.MaxRetry(3),
		asynq.Timeout(5*time.Minute),
	); err != nil {
		return fmt.Errorf("register notifications cleanup cron: %w", err)
	}

	if err := srv.Start(mux); err != nil {
		return fmt.Errorf("start asynq server: %w", err)
	}
	if err := scheduler.Start(); err != nil {
		srv.Shutdown()
		return fmt.Errorf("start asynq scheduler: %w", err)
	}
	if err := trendingRefresher.RefreshAll(bootCtx); err != nil {
		logger.Warn("worker_trending_warmup_failed", "error", err)
	}
	logger.Info("worker process started", "env", cfg.AppEnv)

	<-ctx.Done()
	logger.Info("worker process shutting down")
	scheduler.Shutdown()
	srv.Shutdown()
	logger.Info("worker process stopped")
	return nil
}
