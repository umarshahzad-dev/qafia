package platform

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultMinPoolMaxConns = int32(25)

// BuildDBPoolConfig parses databaseURL and applies Qafia's default pool sizing
// (MaxConns >= 25) unless pool_max_conns is explicitly specified in the URL.
func BuildDBPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	if !hasExplicitPoolMaxConns(databaseURL) && cfg.MaxConns < defaultMinPoolMaxConns {
		cfg.MaxConns = defaultMinPoolMaxConns
	}
	return cfg, nil
}

func hasExplicitPoolMaxConns(databaseURL string) bool {
	if u, err := url.Parse(strings.TrimSpace(databaseURL)); err == nil && u.Scheme != "" {
		return strings.TrimSpace(u.Query().Get("pool_max_conns")) != ""
	}
	for _, field := range strings.Fields(databaseURL) {
		if strings.HasPrefix(field, "pool_max_conns=") && len(field) > len("pool_max_conns=") {
			return true
		}
	}
	return false
}

// NewDBPool creates a PostgreSQL connection pool and verifies connectivity via Ping.
func NewDBPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := BuildDBPoolConfig(databaseURL)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}
