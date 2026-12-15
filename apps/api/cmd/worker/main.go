// Package main runs the Qafia background worker process.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// shortcut: minimal worker stub until asynq queues are added in M0-3/M1.
	logger.Info("worker process started")
	<-ctx.Done()
	logger.Info("worker process stopped")
}
