package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func TestExportOpenAPICLI(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "nested", "openapi.yaml")
	var stdout bytes.Buffer

	err := run(context.Background(), []string{"--export-openapi", outPath}, func(string) string {
		return ""
	}, platform.NewLogger(io.Discard), &stdout)
	if err != nil {
		t.Fatalf("run --export-openapi failed: %v", err)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read exported openapi.yaml: %v", err)
	}
	content := string(raw)
	if strings.Contains(content, "\r\n") {
		t.Fatal("expected LF line endings in exported openapi.yaml")
	}
	if !strings.Contains(content, "openapi: 3.1") {
		t.Fatalf("expected OpenAPI 3.1 header, got:\n%s", content[:min(len(content), 200)])
	}
	if !strings.Contains(content, "/api/v1/languages:") {
		t.Fatal("expected /api/v1/languages path in exported openapi.yaml")
	}
}

func TestPromoteAdminCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_test"),
		postgres.WithUsername("qafia"),
		postgres.WithPassword("qafia"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(pgContainer); termErr != nil {
			t.Errorf("terminate postgres container: %v", termErr)
		}
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, connStr); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, connStr)
	if err != nil {
		t.Fatalf("NewDBPool: %v", err)
	}
	t.Cleanup(pool.Close)

	now := time.Now().UTC()
	verifiedID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	unverifiedID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}

	insertSQL := `
		INSERT INTO users (id, email, username, display_name, email_verified, age_confirmed_at, terms_accepted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)`
	if _, err := pool.Exec(ctx, insertSQL, verifiedID, "verified@example.com", "verified_poet", "Verified Poet", true, now); err != nil {
		t.Fatalf("insert verified user: %v", err)
	}
	if _, err := pool.Exec(ctx, insertSQL, unverifiedID, "pending@example.com", "pending_poet", "Pending Poet", false, now); err != nil {
		t.Fatalf("insert unverified user: %v", err)
	}

	getenv := func(key string) string {
		if key == "DATABASE_URL" {
			return connStr
		}
		return ""
	}

	t.Run("unknown email fails", func(t *testing.T) {
		var stdout bytes.Buffer
		err := run(ctx, []string{"--promote-admin", "nobody@example.com"}, getenv, platform.NewLogger(io.Discard), &stdout)
		if err == nil {
			t.Fatal("expected error for unknown email")
		}
	})

	t.Run("unverified user fails", func(t *testing.T) {
		var stdout bytes.Buffer
		err := run(ctx, []string{"--promote-admin", "pending@example.com"}, getenv, platform.NewLogger(io.Discard), &stdout)
		if err == nil {
			t.Fatal("expected error for unverified user")
		}
		var role string
		if qErr := pool.QueryRow(ctx, `SELECT role FROM users WHERE id = $1`, unverifiedID).Scan(&role); qErr != nil {
			t.Fatalf("query unverified role: %v", qErr)
		}
		if role != "user" {
			t.Fatalf("unverified user role = %q, want user", role)
		}
	})

	t.Run("verified user promotes case-insensitively", func(t *testing.T) {
		var stdout bytes.Buffer
		err := run(ctx, []string{"--promote-admin", "Verified@Example.com"}, getenv, platform.NewLogger(io.Discard), &stdout)
		if err != nil {
			t.Fatalf("expected promotion success, got error: %v", err)
		}
		if !strings.Contains(stdout.String(), "role=admin") {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
		var role string
		if qErr := pool.QueryRow(ctx, `SELECT role FROM users WHERE id = $1`, verifiedID).Scan(&role); qErr != nil {
			t.Fatalf("query promoted role: %v", qErr)
		}
		if role != "admin" {
			t.Fatalf("promoted user role = %q, want admin", role)
		}
	})
}
