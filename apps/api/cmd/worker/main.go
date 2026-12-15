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
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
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

	s3Client, err := platform.NewS3Client(bootCtx, cfg)
	if err != nil {
		return fmt.Errorf("init s3 client: %w", err)
	}

	redisOpt, err := asynq.ParseRedisURI(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("parse redis uri: %w", err)
	}

	srv := asynq.NewServer(redisOpt, asynq.Config{
		Concurrency: 10,
	})
	mux := platform.NewWorkerMux(cfg.AppBaseURL, mailer, s3Client, logger)

	if err := srv.Start(mux); err != nil {
		return fmt.Errorf("start asynq server: %w", err)
	}
	logger.Info("worker process started", "env", cfg.AppEnv)

	<-ctx.Done()
	logger.Info("worker process shutting down")
	srv.Shutdown()
	logger.Info("worker process stopped")
	return nil
}
