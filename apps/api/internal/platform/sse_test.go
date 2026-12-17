package platform_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

func TestSSEBrokerIntegration(t *testing.T) {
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
	broker := platform.NewSSEBroker(redisClient, logger).WithHeartbeat(80 * time.Millisecond)

	router := platform.NewRouter(platform.Dependencies{
		Config: platform.Config{
			AppEnv:         "development",
			AllowedOrigins: []string{"http://localhost:5173"},
		},
		Logger: logger,
		Redis:  platform.RedisPinger{Client: redisClient},
		RegisterRawV1: func(r chi.Router) {
			r.Get("/events/stream", broker.StreamHandler())
		},
	})

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	userID := uuid.Must(uuid.NewV7())

	t.Run("missing or invalid ticket returns 401 JSON envelope", func(t *testing.T) {
		for _, path := range []string{"/api/v1/events/stream", "/api/v1/events/stream?ticket=not-a-valid-ticket"} {
			resp, reqErr := http.Get(srv.URL + path)
			if reqErr != nil {
				t.Fatalf("GET %s: %v", path, reqErr)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("GET %s status = %d, want 401; body=%s", path, resp.StatusCode, string(body))
			}
			if !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
				t.Fatalf("expected JSON content-type, got %q", resp.Header.Get("Content-Type"))
			}
			var env platform.ErrorResponse
			if err := json.Unmarshal(body, &env); err != nil {
				t.Fatalf("unmarshal error envelope: %v", err)
			}
			if env.ErrorBody.Code != platform.CodeUnauthenticated || env.ErrorBody.RequestID == "" {
				t.Fatalf("unexpected error envelope: %+v", env.ErrorBody)
			}
		}
	})

	t.Run("unknown route under /api/v1 still returns JSON 404 envelope with RegisterRawV1", func(t *testing.T) {
		resp, reqErr := http.Get(srv.URL + "/api/v1/does-not-exist")
		if reqErr != nil {
			t.Fatalf("GET unknown route: %v", reqErr)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, string(body))
		}
		var env platform.ErrorResponse
		if err := json.Unmarshal(body, &env); err != nil {
			t.Fatalf("unmarshal error envelope: %v", err)
		}
		if env.ErrorBody.Code != platform.CodeNotFound {
			t.Fatalf("code = %q, want %s", env.ErrorBody.Code, platform.CodeNotFound)
		}
	})

	t.Run("single-use ticket streams connected, events, heartbeat, blocks reuse, and closes on revoke", func(t *testing.T) {
		ticket, expiresIn, errResp := broker.IssueTicket(ctx, userID)
		if errResp != nil {
			t.Fatalf("IssueTicket: %+v", errResp)
		}
		if ticket == "" || expiresIn != 30 {
			t.Fatalf("unexpected ticket result: len=%d expiresIn=%d", len(ticket), expiresIn)
		}
		if strings.Contains(logBuf.String(), ticket) {
			t.Fatalf("ticket leaked to logger: %s", logBuf.String())
		}

		streamCtx, streamCancel := context.WithTimeout(ctx, 5*time.Second)
		defer streamCancel()

		req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, srv.URL+"/api/v1/events/stream?ticket="+ticket, nil)
		if err != nil {
			t.Fatalf("NewRequestWithContext: %v", err)
		}
		req.Header.Set("Origin", "http://localhost:5173")

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("connect stream: %v", err)
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("stream status = %d, want 200; body=%s", resp.StatusCode, string(body))
		}
		if got := resp.Header.Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
			t.Fatalf("Content-Type = %q", got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache, no-transform" {
			t.Fatalf("Cache-Control = %q", got)
		}
		if got := resp.Header.Get("X-Accel-Buffering"); got != "no" {
			t.Fatalf("X-Accel-Buffering = %q", got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
			t.Fatalf("CORS Allow-Origin = %q", got)
		}

		// Reusing the ticket must fail with 401.
		reuseResp, err := http.Get(srv.URL + "/api/v1/events/stream?ticket=" + ticket)
		if err != nil {
			t.Fatalf("reuse GET: %v", err)
		}
		_ = reuseResp.Body.Close()
		if reuseResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("reuse status = %d, want 401", reuseResp.StatusCode)
		}

		linesCh := make(chan string, 32)
		readErrCh := make(chan error, 1)
		go func() {
			scanner := bufio.NewScanner(resp.Body)
			for scanner.Scan() {
				linesCh <- scanner.Text()
			}
			readErrCh <- scanner.Err()
		}()

		waitForLine := func(want string) {
			t.Helper()
			deadline := time.After(2 * time.Second)
			for {
				select {
				case line := <-linesCh:
					if line == want {
						return
					}
				case err := <-readErrCh:
					t.Fatalf("stream ended before %q: err=%v", want, err)
				case <-deadline:
					t.Fatalf("timed out waiting for SSE line %q", want)
				}
			}
		}

		waitForLine(": connected")

		notifID := uuid.Must(uuid.NewV7()).String()
		if err := broker.PublishEvent(ctx, userID, platform.SSEEvent{
			ID:    notifID,
			Event: "notification",
			Data:  json.RawMessage(`{"id":"` + notifID + `","type":"poem_liked"}`),
		}); err != nil {
			t.Fatalf("PublishEvent notification: %v", err)
		}

		waitForLine("id: " + notifID)
		waitForLine("event: notification")
		waitForLine(`data: {"id":"` + notifID + `","type":"poem_liked"}`)

		// Heartbeat ping arrives automatically.
		waitForLine(": ping")

		// Revoking user stream terminates SSE connection cleanly.
		if err := broker.RevokeUserStream(ctx, userID); err != nil {
			t.Fatalf("RevokeUserStream: %v", err)
		}

		select {
		case err := <-readErrCh:
			if err != nil {
				t.Fatalf("expected clean EOF on stream revoke, got %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for stream to close after RevokeUserStream")
		}
	})

	t.Run("redis outage returns 503 SERVICE_UNAVAILABLE for ticket and stream", func(t *testing.T) {
		if err := redisClient.Close(); err != nil {
			t.Fatalf("close redisClient: %v", err)
		}

		_, _, errResp := broker.IssueTicket(ctx, userID)
		if errResp == nil || errResp.GetStatus() != http.StatusServiceUnavailable || errResp.ErrorBody.Code != platform.CodeServiceUnavailable {
			t.Fatalf("expected 503 SERVICE_UNAVAILABLE from IssueTicket, got %+v", errResp)
		}

		resp, err := http.Get(srv.URL + "/api/v1/events/stream?ticket=valid-length-ticket-123456")
		if err != nil {
			t.Fatalf("GET stream on redis outage: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("stream status = %d, want 503", resp.StatusCode)
		}
	})
}
