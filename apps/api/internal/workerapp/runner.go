// Package workerapp wires and manages the lifecycle of Qafia's asynq background worker and cron scheduler.
package workerapp

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/ai"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
)

// Runner owns a started asynq Server and periodic Scheduler.
type Runner struct {
	srv       *asynq.Server
	scheduler *asynq.Scheduler
	logger    *slog.Logger
	stopOnce  sync.Once
}

// Start initializes domain task handlers, starts the asynq server and cron scheduler,
// and performs best-effort trending cache warmup.
func Start(
	ctx context.Context,
	cfg platform.Config,
	pool *pgxpool.Pool,
	redisClient *redis.Client,
	s3Client platform.S3Client,
	logger *slog.Logger,
) (*Runner, error) {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}

	mailer, err := platform.NewEmailSender(cfg)
	if err != nil {
		return nil, fmt.Errorf("init email sender: %w", err)
	}

	redisOpt, err := asynq.ParseRedisURI(cfg.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis uri: %w", err)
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
	if err := registerSchedules(scheduler); err != nil {
		return nil, err
	}

	if err := srv.Start(mux); err != nil {
		return nil, fmt.Errorf("start asynq server: %w", err)
	}
	if err := scheduler.Start(); err != nil {
		srv.Shutdown()
		return nil, fmt.Errorf("start asynq scheduler: %w", err)
	}

	if err := trendingRefresher.RefreshAll(ctx); err != nil {
		logger.Warn("worker_trending_warmup_failed", "error", err)
	}

	return &Runner{
		srv:       srv,
		scheduler: scheduler,
		logger:    logger,
	}, nil
}

func registerSchedules(scheduler *asynq.Scheduler) error {
	jobs := []struct {
		spec     string
		taskType string
		timeout  time.Duration
		label    string
	}{
		{"0 3 * * *", platform.TaskTypeMediaCleanupOrphans, 5 * time.Minute, "orphan media cleanup"},
		{"*/15 * * * *", platform.TaskTypeDiscoveryRefreshTrending, 2 * time.Minute, "discovery trending refresh"},
		{"30 3 * * *", platform.TaskTypeNotificationsCleanup, 5 * time.Minute, "notifications cleanup"},
	}

	for _, job := range jobs {
		if _, err := scheduler.Register(
			job.spec,
			asynq.NewTask(job.taskType, nil),
			asynq.MaxRetry(3),
			asynq.Timeout(job.timeout),
		); err != nil {
			return fmt.Errorf("register %s cron: %w", job.label, err)
		}
	}
	return nil
}

// Shutdown gracefully stops the scheduler and asynq server. Safe to call multiple times or on nil.
func (r *Runner) Shutdown() {
	if r == nil {
		return
	}
	r.stopOnce.Do(func() {
		if r.scheduler != nil {
			r.scheduler.Shutdown()
		}
		if r.srv != nil {
			r.srv.Shutdown()
		}
		if r.logger != nil {
			r.logger.Info("worker runner stopped")
		}
	})
}
