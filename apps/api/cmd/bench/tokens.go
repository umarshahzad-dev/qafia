package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	defaultTokenCount = 200
	defaultTokensOut  = "benchmarks/k6/.tokens.json"
	defaultTokensWait = 30 * time.Second
)

type tokensConfig struct {
	DBURL   string
	Count   int
	OutPath string
	Timeout time.Duration
}

type tokenEntry struct {
	UserID          uuid.UUID `json:"userId"`
	Username        string    `json:"username"`
	PrimaryLanguage string    `json:"primaryLanguage"`
	Token           string    `json:"token"`
}

func runTokens(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	fs := flag.NewFlagSet("tokens", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	dbFlag := fs.String("db", "", "PostgreSQL connection string (defaults to DATABASE_URL)")
	countFlag := fs.Int("count", defaultTokenCount, "Number of balanced active user JWTs to export")
	outFlag := fs.String("out", defaultTokensOut, "Output JSON file path")
	timeoutFlag := fs.Duration("timeout", defaultTokensWait, "Database query timeout")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse tokens flags: %w", err)
	}

	cfg := tokensConfig{
		DBURL:   resolveDBURL(*dbFlag, getenv),
		Count:   *countFlag,
		OutPath: strings.TrimSpace(*outFlag),
		Timeout: *timeoutFlag,
	}
	return exportTokens(ctx, cfg, getenv, stdout, logger)
}

func validateTokensEnv(cfg tokensConfig, getenv func(string) string) (string, error) {
	if getenv != nil && strings.EqualFold(strings.TrimSpace(getenv("APP_ENV")), "production") {
		return "", errors.New("refusing to export benchmark tokens when APP_ENV=production")
	}
	var secret string
	if getenv != nil {
		secret = getenv("JWT_ACCESS_SECRET")
	}
	if len(secret) < 32 {
		return "", fmt.Errorf("JWT_ACCESS_SECRET must be at least 32 bytes (got %d)", len(secret))
	}
	if cfg.Count < 1 {
		return "", errors.New("--count must be >= 1")
	}
	if cfg.OutPath == "" {
		return "", errors.New("--out must not be empty")
	}
	if cfg.DBURL == "" {
		return "", errors.New("database URL is required via --db or DATABASE_URL")
	}
	if cfg.Timeout <= 0 {
		return "", errors.New("--timeout must be > 0")
	}
	return secret, nil
}

func exportTokens(ctx context.Context, cfg tokensConfig, getenv func(string) string, stdout io.Writer, logger *slog.Logger) error {
	secret, err := validateTokensEnv(cfg, getenv)
	if err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	pool, err := platform.NewDBPool(runCtx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	const query = `
WITH ranked AS (
    SELECT
        id,
        username,
        role,
        token_version,
        primary_language,
        ROW_NUMBER() OVER (PARTITION BY primary_language ORDER BY following_count DESC, id ASC) AS rn
    FROM users
    WHERE status = 'active'
      AND email_verified = TRUE
      AND primary_language IN ('en', 'ur', 'tr', 'bn', 'ar')
)
SELECT id, username, role, token_version, primary_language
FROM ranked
ORDER BY rn ASC, primary_language ASC
LIMIT $1
`

	rows, err := pool.Query(runCtx, query, cfg.Count)
	if err != nil {
		return fmt.Errorf("query seeded active users: %w", err)
	}
	defer rows.Close()

	now := time.Now().UTC()
	entries := make([]tokenEntry, 0, cfg.Count)
	langCounts := make(map[string]int, 5)

	for rows.Next() {
		var (
			id           uuid.UUID
			username     string
			role         string
			tokenVersion int32
			primaryLang  string
		)
		if scanErr := rows.Scan(&id, &username, &role, &tokenVersion, &primaryLang); scanErr != nil {
			return fmt.Errorf("scan user row: %w", scanErr)
		}
		tok, signErr := auth.SignAccessToken(secret, id, role, tokenVersion, now)
		if signErr != nil {
			return fmt.Errorf("sign access token for %s: %w", username, signErr)
		}
		entries = append(entries, tokenEntry{
			UserID:          id,
			Username:        username,
			PrimaryLanguage: primaryLang,
			Token:           tok,
		})
		langCounts[primaryLang]++
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate user rows: %w", err)
	}
	if len(entries) < cfg.Count {
		return fmt.Errorf("expected at least %d active verified users across supported languages, found %d", cfg.Count, len(entries))
	}

	payload, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal tokens json: %w", err)
	}
	payload = append(payload, '\n')

	dir := filepath.Dir(cfg.OutPath)
	if dir != "." && dir != "" {
		if mkErr := os.MkdirAll(dir, 0o750); mkErr != nil {
			return fmt.Errorf("create output directory %s: %w", dir, mkErr)
		}
	}
	if writeErr := os.WriteFile(cfg.OutPath, payload, 0o600); writeErr != nil {
		return fmt.Errorf("write tokens file %s: %w", cfg.OutPath, writeErr)
	}

	logger.Info("exported benchmark tokens", "count", len(entries), "out", cfg.OutPath, "languages", langCounts)
	_, _ = fmt.Fprintf(stdout, "Exported %d benchmark JWTs to %s (languages=%v)\n", len(entries), cfg.OutPath, langCounts)
	return nil
}
