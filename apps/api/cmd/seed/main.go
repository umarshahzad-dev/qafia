// Package main runs the Qafia synthetic data seeder CLI.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	defaultUsers    = 5000
	defaultPoems    = 100000
	defaultSeed     = uint64(42)
	defaultPassword = "SeedPass123!"
)

func main() {
	logger := platform.NewLogger(os.Stdout)

	if err := run(context.Background(), os.Args[1:], os.Getenv, logger); err != nil {
		logger.Error("seed failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, logger *slog.Logger) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	usersFlag := fs.Int("users", defaultUsers, "Number of synthetic users to generate")
	poemsFlag := fs.Int("poems", defaultPoems, "Number of synthetic poems to generate")
	seedFlag := fs.Uint64("seed", defaultSeed, "Deterministic PRNG seed")
	anchorFlag := fs.String("anchor", "", "RFC3339 anchor timestamp (default: current UTC time truncated to seconds)")
	resetFlag := fs.Bool("reset", false, "Truncate seeded tables before inserting")
	dbFlag := fs.String("db", "", "PostgreSQL connection string (defaults to DATABASE_URL)")
	passwordFlag := fs.String("password", defaultPassword, "Shared password for seeded users (min 8 chars)")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}

	anchor := time.Now().UTC().Truncate(time.Second)
	if trimmed := strings.TrimSpace(*anchorFlag); trimmed != "" {
		parsed, err := time.Parse(time.RFC3339, trimmed)
		if err != nil {
			return fmt.Errorf("invalid --anchor timestamp (expected RFC3339): %w", err)
		}
		anchor = parsed.UTC()
	}

	dbURL := strings.TrimSpace(*dbFlag)
	if dbURL == "" && getenv != nil {
		dbURL = strings.TrimSpace(getenv("DATABASE_URL"))
	}

	cfg := seedConfig{
		Users:    *usersFlag,
		Poems:    *poemsFlag,
		Seed:     *seedFlag,
		Anchor:   anchor,
		Reset:    *resetFlag,
		DBURL:    dbURL,
		Password: *passwordFlag,
	}

	_, err := seedDatabase(ctx, cfg, getenv, logger)
	return err
}
