package platform_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func TestClientIPIgnoresXForwardedFor(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil)
	req.RemoteAddr = "198.51.100.42:54321"
	req.Header.Set("X-Forwarded-For", "203.0.113.1, 10.0.0.1")

	if got := platform.ClientIP(req); got != "198.51.100.42" {
		t.Fatalf("ClientIP = %q, want 198.51.100.42", got)
	}

	reqV6 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil)
	reqV6.RemoteAddr = "[2001:db8::1]:8080"
	if got := platform.ClientIP(reqV6); got != "2001:db8::1" {
		t.Fatalf("ClientIP IPv6 = %q, want 2001:db8::1", got)
	}
}

func TestRateLimiterIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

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

	redisClient, err := platform.NewRedisClient(ctx, redisURL)
	if err != nil {
		t.Fatalf("NewRedisClient: %v", err)
	}
	t.Cleanup(func() {
		_ = redisClient.Close()
	})

	var logBuf bytes.Buffer
	logger := platform.NewLogger(&logBuf)
	limiter := platform.NewRateLimiter(redisClient, logger)

	current := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	limiter.WithClock(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	})

	t.Run("sliding window enforces limit and recovers after window", func(t *testing.T) {
		rule := platform.RateLimitRule{
			Group:    "test_window",
			Limit:    3,
			Window:   10 * time.Second,
			FailMode: platform.FailClosed,
		}

		for i := 0; i < 3; i++ {
			if errResp := limiter.Check(ctx, rule, "192.0.2.10"); errResp != nil {
				t.Fatalf("request %d unexpectedly rejected: %+v", i+1, errResp)
			}
		}

		rejected := limiter.Check(ctx, rule, "192.0.2.10")
		if rejected == nil {
			t.Fatal("expected 4th request to be rate limited")
		}
		if rejected.GetStatus() != http.StatusTooManyRequests || rejected.ErrorBody.Code != platform.CodeRateLimited {
			t.Fatalf("unexpected rejection: status=%d code=%s", rejected.GetStatus(), rejected.ErrorBody.Code)
		}
		if retry := rejected.GetHeaders().Get("Retry-After"); retry == "" || retry == "0" {
			t.Fatalf("expected Retry-After >= 1, got %q", retry)
		}

		// Different subject is unaffected.
		if errResp := limiter.Check(ctx, rule, "192.0.2.11"); errResp != nil {
			t.Fatalf("other subject unexpectedly rejected: %+v", errResp)
		}

		// Advance clock past window.
		clockMu.Lock()
		current = current.Add(11 * time.Second)
		clockMu.Unlock()

		if errResp := limiter.Check(ctx, rule, "192.0.2.10"); errResp != nil {
			t.Fatalf("request after window expiry unexpectedly rejected: %+v", errResp)
		}
	})

	t.Run("Huma middleware emits 429 with Retry-After and requestId", func(t *testing.T) {
		router := platform.NewRouter(platform.Dependencies{
			Config:      platform.Config{AppEnv: "development"},
			Logger:      logger,
			RateLimiter: limiter,
			RegisterV1: func(v1 *huma.Group) {
				huma.Register(v1, huma.Operation{
					OperationID: "test-limited-endpoint",
					Method:      http.MethodPost,
					Path:        "/test-limit",
					Middlewares: huma.Middlewares{
						limiter.HumaMiddleware(platform.RateLimitAuth, func(hctx huma.Context) string {
							return platform.ClientIPFromAddr(hctx.RemoteAddr())
						}),
					},
				}, func(_ context.Context, _ *struct{}) (*struct{}, error) {
					return &struct{}{}, nil
				})
			},
		})

		for i := 0; i < 10; i++ {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/test-limit", nil)
			req.RemoteAddr = "198.51.100.77:1000"
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("request %d status = %d, want 204", i+1, rec.Code)
			}
		}

		req := httptest.NewRequest(http.MethodPost, "/api/v1/test-limit", nil)
		req.RemoteAddr = "198.51.100.77:1001"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("11th request status = %d, want 429; body=%s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header on 429 response")
		}
		var env platform.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal 429 error: %v", err)
		}
		if env.ErrorBody.Code != platform.CodeRateLimited || env.ErrorBody.RequestID == "" {
			t.Fatalf("unexpected 429 error envelope: %+v", env.ErrorBody)
		}
	})

	t.Run("Redis outage fails closed on auth and fails open on read", func(t *testing.T) {
		if err := redisClient.Close(); err != nil {
			t.Fatalf("close redis client: %v", err)
		}

		authErr := limiter.Check(ctx, platform.RateLimitAuth, "198.51.100.88")
		if authErr == nil || authErr.GetStatus() != http.StatusServiceUnavailable || authErr.ErrorBody.Code != platform.CodeServiceUnavailable {
			t.Fatalf("expected 503 SERVICE_UNAVAILABLE on fail-closed auth outage, got %+v", authErr)
		}

		readErr := limiter.Check(ctx, platform.RateLimitRead, "198.51.100.88")
		if readErr != nil {
			t.Fatalf("expected nil on fail-open read outage, got %+v", readErr)
		}

		if !strings.Contains(logBuf.String(), "rate_limiter_unavailable") {
			t.Fatalf("expected warning log on redis outage, got %s", logBuf.String())
		}
	})
}
