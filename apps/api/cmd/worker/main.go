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

	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/workerapp"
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

	runner, err := workerapp.Start(bootCtx, cfg, pool, redisClient, s3Client, logger)
	if err != nil {
		return err
	}
	defer runner.Shutdown()

	logger.Info("worker process started", "env", cfg.AppEnv)

	<-ctx.Done()
	logger.Info("worker process shutting down")
	runner.Shutdown()
	return nil
}
