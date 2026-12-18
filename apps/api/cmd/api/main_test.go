package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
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

func TestEmbeddedWorkerLifecycle(t *testing.T) {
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

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(redisContainer); termErr != nil {
			t.Errorf("terminate redis container: %v", termErr)
		}
	})

	pgURL, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate ephemeral port: %v", err)
	}
	port := fmt.Sprintf("%d", ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close()

	env := map[string]string{
		"APP_ENV":           "development",
		"PORT":              port,
		"APP_BASE_URL":      "http://localhost:5173",
		"ALLOWED_ORIGINS":   "http://localhost:5173",
		"COOKIE_SECURE":     "false",
		"EMBED_WORKER":      "true",
		"DATABASE_URL":      pgURL,
		"REDIS_URL":         redisURL,
		"JWT_ACCESS_SECRET": "dev-only-change-me-32-byte-secret-key",
		"S3_BUCKET":         "qafia-media",
		"S3_REGION":         "us-east-1",
		"MAIL_PROVIDER":     "smtp",
		"SMTP_ADDR":         "127.0.0.1:1025",
		"MAIL_FROM":         "Qafia <no-reply@qafia.local>",
	}

	runCtx, runCancel := context.WithCancel(ctx)
	defer runCancel()

	var logBuf bytes.Buffer
	var stdout bytes.Buffer
	errCh := make(chan error, 1)
	go func() {
		errCh <- run(runCtx, nil, func(k string) string { return env[k] }, platform.NewLogger(&logBuf), &stdout)
	}()

	client := &http.Client{Timeout: 2 * time.Second}
	readyURL := "http://127.0.0.1:" + port + "/readyz"
	deadline := time.Now().Add(20 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		resp, reqErr := client.Get(readyURL)
		if reqErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		select {
		case runErr := <-errCh:
			t.Fatalf("api exited before /readyz succeeded: %v\nlogs:\n%s", runErr, logBuf.String())
		case <-time.After(150 * time.Millisecond):
		}
	}
	if !ready {
		runCancel()
		t.Fatalf("timed out waiting for /readyz; logs:\n%s", logBuf.String())
	}

	runCancel()
	select {
	case runErr := <-errCh:
		if runErr != nil {
			t.Fatalf("expected clean shutdown, got error: %v\nlogs:\n%s", runErr, logBuf.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("timed out waiting for embedded worker shutdown; logs:\n%s", logBuf.String())
	}

	logs := logBuf.String()
	if !strings.Contains(logs, "embedded worker started") || !strings.Contains(logs, "worker runner stopped") {
		t.Fatalf("expected embedded worker lifecycle logs, got:\n%s", logs)
	}
}
