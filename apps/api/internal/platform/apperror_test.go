package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

func TestHumaCustomErrorEnvelope(t *testing.T) {
	InitHumaErrors()

	r := chi.NewRouter()
	r.Use(RequestID)
	apiCfg := huma.DefaultConfig("Test", "1.0.0")
	api := humachi.New(r, apiCfg)

	type sampleInput struct {
		Body struct {
			Title string `json:"title" minLength:"3" maxLength:"20"`
		}
	}
	type sampleOutput struct {
		Body struct {
			OK bool `json:"ok"`
		}
	}

	huma.Register(api, huma.Operation{
		OperationID: "create-sample",
		Method:      http.MethodPost,
		Path:        "/api/v1/samples",
	}, func(_ context.Context, _ *sampleInput) (*sampleOutput, error) {
		return &sampleOutput{}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "rate-limited",
		Method:      http.MethodGet,
		Path:        "/api/v1/limited",
	}, func(_ context.Context, _ *struct{}) (*sampleOutput, error) {
		return nil, RateLimited("", "Too many requests.", 42)
	})

	huma.Register(api, huma.Operation{
		OperationID: "internal-err",
		Method:      http.MethodGet,
		Path:        "/api/v1/boom",
	}, func(_ context.Context, _ *struct{}) (*sampleOutput, error) {
		return nil, Internal(errors.New("secret postgres password leaked"))
	})

	t.Run("422 validation error uses custom envelope without RFC9457 keys", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/samples", bytes.NewBufferString(`{"title":"a"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(HeaderRequestID, "req-validation-123")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
		}

		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		for _, rfcKey := range []string{"type", "title", "status", "detail", "errors"} {
			if _, exists := raw[rfcKey]; exists {
				t.Fatalf("unexpected RFC 9457 key %q in body: %s", rfcKey, rec.Body.String())
			}
		}

		var env ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal ErrorResponse: %v", err)
		}
		if env.ErrorBody.Code != CodeValidationError {
			t.Fatalf("code = %q, want %s", env.ErrorBody.Code, CodeValidationError)
		}
		if env.ErrorBody.RequestID != "req-validation-123" {
			t.Fatalf("requestId = %q, want req-validation-123", env.ErrorBody.RequestID)
		}
		if len(env.ErrorBody.Fields["title"]) == 0 {
			t.Fatalf("expected validation message for field 'title', got %+v", env.ErrorBody.Fields)
		}
	})

	t.Run("429 RateLimited emits Retry-After header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/limited", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 429", rec.Code)
		}
		if got := rec.Header().Get("Retry-After"); got != "42" {
			t.Fatalf("Retry-After = %q, want 42", got)
		}
	})

	t.Run("Internal masks raw error message", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/boom", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret postgres password leaked") {
			t.Fatalf("raw error leaked in response body: %s", rec.Body.String())
		}
		var env ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal ErrorResponse: %v", err)
		}
		if env.ErrorBody.Code != CodeInternalError {
			t.Fatalf("code = %q, want %s", env.ErrorBody.Code, CodeInternalError)
		}
	})
}

func TestAppErrorConstructors(t *testing.T) {
	cases := []struct {
		err      *ErrorResponse
		status   int
		code     string
		retryHdr string
	}{
		{BadRequest("bad"), http.StatusBadRequest, CodeBadRequest, ""},
		{Unauthorized(CodeInvalidCredentials, "bad creds"), http.StatusUnauthorized, CodeInvalidCredentials, ""},
		{Unauthorized(CodeTokenReuseDetected, "reused"), http.StatusUnauthorized, CodeTokenReuseDetected, ""},
		{Forbidden(CodeEmailNotVerified, "verify"), http.StatusForbidden, CodeEmailNotVerified, ""},
		{Forbidden(CodeAccountSuspended, "suspended"), http.StatusForbidden, CodeAccountSuspended, ""},
		{NotFound("", "missing"), http.StatusNotFound, CodeNotFound, ""},
		{Conflict(CodeUsernameTaken, "taken"), http.StatusConflict, CodeUsernameTaken, ""},
		{Conflict(CodeRegistrationConflict, "conflict"), http.StatusConflict, CodeRegistrationConflict, ""},
		{Conflict(CodeEmailExistsUnverified, "unverified"), http.StatusConflict, CodeEmailExistsUnverified, ""},
		{Conflict(CodeAIJobInProgress, "busy"), http.StatusConflict, CodeAIJobInProgress, ""},
		{OnboardingRequired("need onboarding"), http.StatusUnprocessableEntity, CodeOnboardingRequired, ""},
		{ValidationError("", map[string][]string{"title": {"required"}}), http.StatusUnprocessableEntity, CodeValidationError, ""},
		{RateLimited("", "slow down", 15), http.StatusTooManyRequests, CodeRateLimited, "15"},
		{AIQuotaExceeded("quota reached", 3600), http.StatusTooManyRequests, CodeAIQuotaExceeded, "3600"},
		{Internal(errors.New("db down")), http.StatusInternalServerError, CodeInternalError, ""},
		{ServiceUnavailable("unavailable"), http.StatusServiceUnavailable, CodeServiceUnavailable, ""},
	}

	for _, tc := range cases {
		if tc.err.GetStatus() != tc.status {
			t.Errorf("code %s: status = %d, want %d", tc.code, tc.err.GetStatus(), tc.status)
		}
		if tc.err.ErrorBody.Code != tc.code {
			t.Errorf("code = %q, want %q", tc.err.ErrorBody.Code, tc.code)
		}
		if tc.retryHdr != "" && tc.err.GetHeaders().Get("Retry-After") != tc.retryHdr {
			t.Errorf("code %s: Retry-After = %q, want %q", tc.code, tc.err.GetHeaders().Get("Retry-After"), tc.retryHdr)
		}
	}
}
