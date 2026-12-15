package platform_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func TestServerIntegration(t *testing.T) {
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

	pgConnStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}
	if err := apidb.MigrateUp(ctx, pgConnStr); err != nil {
		t.Fatalf("migrate up: %v", err)
	}

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(redisContainer); termErr != nil {
			t.Errorf("terminate redis container: %v", termErr)
		}
	})

	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	pool, err := platform.NewDBPool(ctx, pgConnStr)
	if err != nil {
		t.Fatalf("NewDBPool: %v", err)
	}
	t.Cleanup(pool.Close)

	redisClient, err := platform.NewRedisClient(ctx, redisURL)
	if err != nil {
		t.Fatalf("NewRedisClient: %v", err)
	}
	t.Cleanup(func() {
		_ = redisClient.Close()
	})

	router := platform.NewRouter(platform.Dependencies{
		Config: platform.Config{
			AppEnv:         "development",
			AllowedOrigins: []string{"http://localhost:5173"},
		},
		Logger:  platform.NewLogger(io.Discard),
		DB:      pool,
		Redis:   platform.RedisPinger{Client: redisClient},
		Queries: db.New(pool),
		Metrics: platform.NewMetrics(),
	})

	t.Run("GET /healthz returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal healthz: %v", err)
		}
		if body["status"] != "ok" {
			t.Fatalf("status = %q, want ok", body["status"])
		}
	})

	t.Run("GET /readyz returns 200 when healthy", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Status string            `json:"status"`
			Checks map[string]string `json:"checks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal readyz: %v", err)
		}
		if body.Status != "ok" || body.Checks["postgres"] != "ok" || body.Checks["redis"] != "ok" {
			t.Fatalf("unexpected readyz body: %+v", body)
		}
	})

	t.Run("GET /api/v1/languages returns 5 seeded languages in sort_order", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/languages", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var body struct {
			Data []platform.LanguageDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal languages: %v", err)
		}
		wantCodes := []string{"en", "ur", "tr", "bn", "ar"}
		if len(body.Data) != len(wantCodes) {
			t.Fatalf("languages len = %d, want %d: %+v", len(body.Data), len(wantCodes), body.Data)
		}
		for i, code := range wantCodes {
			if body.Data[i].Code != code {
				t.Errorf("language[%d].Code = %q, want %q", i, body.Data[i].Code, code)
			}
		}
	})

	t.Run("invalid route returns custom error envelope with matching X-Request-ID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/unknown-route", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		hdrID := rec.Header().Get(platform.HeaderRequestID)
		if hdrID == "" {
			t.Fatal("expected X-Request-ID response header")
		}
		var env platform.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal error envelope: %v", err)
		}
		if env.ErrorBody.Code != platform.CodeNotFound || env.ErrorBody.RequestID != hdrID {
			t.Fatalf("unexpected error envelope: %+v (header=%q)", env.ErrorBody, hdrID)
		}
	})

	t.Run("GET /metrics returns Prometheus metrics", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		metricsText := rec.Body.String()
		if !strings.Contains(metricsText, "qafia_http_requests_total") {
			t.Fatalf("missing qafia_http_requests_total in /metrics output")
		}
		if !strings.Contains(metricsText, "qafia_http_request_duration_seconds") {
			t.Fatalf("missing qafia_http_request_duration_seconds in /metrics output")
		}
	})

	t.Run("GET /readyz returns 503 error envelope when redis is closed", func(t *testing.T) {
		if err := redisClient.Close(); err != nil {
			t.Fatalf("close redis client: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
		}
		var env platform.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal readyz error: %v", err)
		}
		if env.ErrorBody.Code != platform.CodeServiceUnavailable {
			t.Fatalf("code = %q, want %s", env.ErrorBody.Code, platform.CodeServiceUnavailable)
		}
		if env.ErrorBody.RequestID == "" || env.ErrorBody.RequestID != rec.Header().Get(platform.HeaderRequestID) {
			t.Fatalf("requestId mismatch: body=%q header=%q", env.ErrorBody.RequestID, rec.Header().Get(platform.HeaderRequestID))
		}
	})
}
