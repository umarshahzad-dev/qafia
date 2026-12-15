package platform

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestRequestIDMiddleware(t *testing.T) {
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := RequestIDFromContext(r.Context())
		_, _ = w.Write([]byte(id))
	}))

	t.Run("generates UUIDv7 when absent", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		gotHdr := rec.Header().Get(HeaderRequestID)
		if gotHdr == "" || gotHdr != rec.Body.String() {
			t.Fatalf("mismatch header=%q body=%q", gotHdr, rec.Body.String())
		}
		parsed, err := uuid.Parse(gotHdr)
		if err != nil {
			t.Fatalf("expected valid UUID, got %q: %v", gotHdr, err)
		}
		if parsed.Version() != 7 {
			t.Fatalf("expected UUIDv7, got v%d", parsed.Version())
		}
	})

	t.Run("preserves valid incoming header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set(HeaderRequestID, "trace-abc_123")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Header().Get(HeaderRequestID) != "trace-abc_123" {
			t.Fatalf("expected preserved request ID, got %q", rec.Header().Get(HeaderRequestID))
		}
	})

	t.Run("replaces invalid or overlong incoming header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		req.Header.Set(HeaderRequestID, strings.Repeat("x", 65))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		got := rec.Header().Get(HeaderRequestID)
		if len(got) == 65 {
			t.Fatal("expected overlong X-Request-ID to be replaced")
		}
		if _, err := uuid.Parse(got); err != nil {
			t.Fatalf("expected replacement UUID, got %q", got)
		}
	})
}

func TestCORSMiddleware(t *testing.T) {
	mw := CORS([]string{"https://qafia.app"})
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("allows listed origin and handles OPTIONS 204", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/languages", nil)
		req.Header.Set("Origin", "https://qafia.app")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://qafia.app" {
			t.Fatalf("Allow-Origin = %q, want https://qafia.app", got)
		}
	})

	t.Run("omits allow-origin for unlisted origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/languages", nil)
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected empty Allow-Origin for unlisted origin, got %q", got)
		}
	})
}

func TestSecurityHeadersMiddleware(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	want := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}
}

func TestBodyLimitMiddleware(t *testing.T) {
	h := RequestID(BodyLimit(1 << 20)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	oversized := bytes.Repeat([]byte("a"), (1<<20)+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/poems", bytes.NewReader(oversized))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	var env ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v", err)
	}
	if env.ErrorBody.Code != CodeBadRequest || env.ErrorBody.RequestID == "" {
		t.Fatalf("unexpected error envelope: %+v", env.ErrorBody)
	}
}

func TestRecovererAndSanitizedAccessLog(t *testing.T) {
	var logBuf bytes.Buffer
	logger := NewLogger(&logBuf)

	h := RequestID(AccessLogMiddleware(logger)(Recoverer(logger)(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("boom secret stack detail")
	}))))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/panic", nil)
	req.Header.Set("Authorization", "Bearer super-secret-jwt-token")
	req.Header.Set("Cookie", "qafia_refresh=super-secret-cookie")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "goroutine") || strings.Contains(rec.Body.String(), "boom secret stack detail") {
		t.Fatalf("panic trace leaked to response body: %s", rec.Body.String())
	}

	var env ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v", err)
	}
	if env.ErrorBody.Code != CodeInternalError || env.ErrorBody.RequestID == "" {
		t.Fatalf("unexpected error envelope: %+v", env.ErrorBody)
	}

	logs := logBuf.String()
	if strings.Contains(logs, "super-secret-jwt-token") || strings.Contains(logs, "super-secret-cookie") {
		t.Fatalf("sensitive headers leaked in access log: %s", logs)
	}
	for _, field := range []string{`"method":"GET"`, `"path":"/api/v1/panic"`, `"status":500`, `"duration_ms"`, `"request_id"`, `"remote_ip"`} {
		if !strings.Contains(logs, field) {
			t.Errorf("expected access log field %s in %s", field, logs)
		}
	}
}
