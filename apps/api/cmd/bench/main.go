// Package main runs the Qafia database EXPLAIN ANALYZE and k6 token export CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func main() {
	logger := platform.NewLogger(os.Stderr)

	if err := run(context.Background(), os.Args[1:], os.Getenv, os.Stdout, logger); err != nil {
		logger.Error("bench failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	if stdout == nil {
		stdout = io.Discard
	}
	if logger == nil {
		logger = platform.NewLogger(io.Discard)
	}
	if len(args) == 0 {
		return errors.New("subcommand is required: explain | tokens")
	}

	subcmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch subcmd {
	case "explain":
		return runExplain(ctx, args[1:], getenv, stdout, logger)
	case "tokens":
		return runTokens(ctx, args[1:], getenv, stdout, logger)
	default:
		return fmt.Errorf("unknown subcommand %q (expected explain or tokens)", args[0])
	}
}

func resolveDBURL(flagVal string, getenv func(string) string) string {
	dbURL := strings.TrimSpace(flagVal)
	if dbURL == "" && getenv != nil {
		dbURL = strings.TrimSpace(getenv("DATABASE_URL"))
	}
	return dbURL
}
