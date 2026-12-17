package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/ai"
)

func TestGeminiProviderAnalyzePoem(t *testing.T) {
	t.Run("sends API key in header and parses valid JSON response", func(t *testing.T) {
		var gotAPIKey string
		var gotQuery string
		var gotMime string
		var hasSchema bool

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAPIKey = r.Header.Get("x-goog-api-key")
			gotQuery = r.URL.RawQuery

			var reqBody map[string]any
			if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
				t.Fatalf("decode gemini request: %v", err)
			}
			genCfg, _ := reqBody["generationConfig"].(map[string]any)
			gotMime, _ = genCfg["responseMimeType"].(string)
			_, hasSchema = genCfg["responseSchema"].(map[string]any)

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"candidates": [{
					"content": {
						"parts": [{
							"text": "{\"form\":\"Ghazal\",\"style\":\"Classical\",\"themes\":[\"longing\",\"night\"],\"rhymeScheme\":\"AA BA CA\",\"meter\":\"Consistent couplet cadence\",\"stanzaPattern\":\"3 couplets\",\"insights\":\"Uses night and candle imagery to evoke quiet longing.\"}"
						}]
					}
				}],
				"usageMetadata": {
					"promptTokenCount": 120,
					"candidatesTokenCount": 64
				}
			}`))
		}))
		defer srv.Close()

		provider := ai.NewGeminiProvider("super-secret-gemini-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
		res, usage, err := provider.AnalyzePoem(context.Background(), ai.AnalysisRequest{
			PoemID:   uuid.New(),
			Title:    "Night Lamp",
			Content:  "The lamp burns low along the quiet stone,\nI keep my vigil in the dark alone.",
			Language: "en",
		})
		if err != nil {
			t.Fatalf("AnalyzePoem: %v", err)
		}
		if gotAPIKey != "super-secret-gemini-key" {
			t.Fatalf("x-goog-api-key = %q, want secret header", gotAPIKey)
		}
		if gotQuery != "" {
			t.Fatalf("expected empty query string, got %q", gotQuery)
		}
		if gotMime != "application/json" || !hasSchema {
			t.Fatalf("unexpected generationConfig: mime=%q hasSchema=%v", gotMime, hasSchema)
		}
		if res.Form != "Ghazal" || len(res.Themes) != 2 || usage.PromptTokens != 120 || usage.CompletionTokens != 64 {
			t.Fatalf("unexpected result/usage: res=%+v usage=%+v", res, usage)
		}
	})

	t.Run("rejects malformed JSON and invalid schema fields as retryable", func(t *testing.T) {
		for _, body := range []string{
			`{"candidates":[{"content":{"parts":[{"text":"not-json"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"{\"form\":\"\",\"style\":\"Lyric\",\"themes\":[\"hope\"],\"rhymeScheme\":\"ABAB\",\"meter\":\"Free\",\"stanzaPattern\":\"Quatrain\",\"insights\":\"Valid insights text here.\"}"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"{\"form\":\"Ode\",\"style\":\"Lyric\",\"themes\":[],\"rhymeScheme\":\"ABAB\",\"meter\":\"Free\",\"stanzaPattern\":\"Quatrain\",\"insights\":\"Valid insights text here.\"}"}]}}]}`,
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			provider := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
			_, _, err := provider.AnalyzePoem(context.Background(), ai.AnalysisRequest{
				PoemID:   uuid.New(),
				Title:    "Test",
				Content:  "Line one\nLine two\nLine three",
				Language: "en",
			})
			srv.Close()

			var pErr *ai.ProviderError
			if !errors.As(err, &pErr) {
				t.Fatalf("expected ProviderError, got %v", err)
			}
			if !pErr.Retryable || errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("expected retryable error for invalid output, got %+v", pErr)
			}
		}
	})

	t.Run("classifies timeout, 5xx/429, 4xx, and missing API key", func(t *testing.T) {
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(250 * time.Millisecond):
				_, _ = w.Write([]byte(`{}`))
			case <-r.Context().Done():
			}
		}))
		defer slowSrv.Close()

		timeoutProvider := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").
			WithBaseURL(slowSrv.URL).
			WithTimeout(30 * time.Millisecond)
		_, _, err := timeoutProvider.AnalyzePoem(context.Background(), ai.AnalysisRequest{
			PoemID:   uuid.New(),
			Title:    "Slow",
			Content:  "Line one\nLine two",
			Language: "en",
		})
		var pErr *ai.ProviderError
		if !errors.As(err, &pErr) || !pErr.Retryable || pErr.Code != "AI_TIMEOUT" {
			t.Fatalf("expected retryable AI_TIMEOUT, got %v", err)
		}

		for _, status := range []int{http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			p := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
			_, _, err := p.AnalyzePoem(context.Background(), ai.AnalysisRequest{PoemID: uuid.New(), Title: "T", Content: "Line one\nLine two", Language: "en"})
			srv.Close()
			if !errors.As(err, &pErr) || !pErr.Retryable {
				t.Fatalf("status %d expected retryable ProviderError, got %v", status, err)
			}
		}

		for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			p := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
			_, _, err := p.AnalyzePoem(context.Background(), ai.AnalysisRequest{PoemID: uuid.New(), Title: "T", Content: "Line one\nLine two", Language: "en"})
			srv.Close()
			if !errors.As(err, &pErr) || pErr.Retryable || !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("status %d expected permanent SkipRetry ProviderError, got %v", status, err)
			}
		}

		noKeyProvider := ai.NewGeminiProvider("", "gemini-2.5-flash")
		_, _, err = noKeyProvider.AnalyzePoem(context.Background(), ai.AnalysisRequest{PoemID: uuid.New(), Title: "T", Content: "Line one\nLine two", Language: "en"})
		if !errors.As(err, &pErr) || pErr.Retryable || !errors.Is(err, asynq.SkipRetry) || pErr.Code != "AI_PROVIDER_UNAVAILABLE" {
			t.Fatalf("missing key expected permanent AI_PROVIDER_UNAVAILABLE, got %v", err)
		}
		if strings.Contains(pErr.Error(), "key=") {
			t.Fatalf("unexpected secret string in error: %v", pErr)
		}
	})
}

func TestGeminiProviderGeneratePoemValidation(t *testing.T) {
	t.Run("accepts matching language/script draft and rejects wrong script or language", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{
				"candidates": [{
					"content": {
						"parts": [{
							"text": "{\"title\":\"Rain on Cobblestones\",\"content\":\"The autumn rain is falling on the stone,\\nAnd in the quiet mist we walk alone.\",\"language\":\"en\"}"
						}]
					}
				}],
				"usageMetadata": {"promptTokenCount": 50, "candidatesTokenCount": 30}
			}`))
		}))
		defer srv.Close()

		provider := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
		draft, usage, err := provider.GeneratePoem(context.Background(), ai.GenerateRequest{
			Topic:    "autumn rain",
			Language: "en",
			Length:   "short",
		})
		if err != nil {
			t.Fatalf("GeneratePoem en: %v", err)
		}
		if draft.Language != "en" || usage.PromptTokens != 50 {
			t.Fatalf("unexpected draft/usage: %+v %+v", draft, usage)
		}

		// Requesting Urdu while model returns English must be rejected.
		_, _, err = provider.GeneratePoem(context.Background(), ai.GenerateRequest{
			Topic:    "autumn rain",
			Language: "ur",
			Length:   "short",
		})
		var pErr *ai.ProviderError
		if !errors.As(err, &pErr) || pErr.Code != "AI_INVALID_OUTPUT" {
			t.Fatalf("expected AI_INVALID_OUTPUT for wrong language, got %v", err)
		}
	})

	t.Run("rejects English draft text even if language field claims ur", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{
				"candidates": [{
					"content": {
						"parts": [{
							"text": "{\"title\":\"Mist\",\"content\":\"The autumn rain is falling on the stone,\\nAnd in the quiet mist we walk alone.\",\"language\":\"ur\"}"
						}]
					}
				}]
			}`))
		}))
		defer srv.Close()

		provider := ai.NewGeminiProvider("test-key", "gemini-2.5-flash").WithBaseURL(srv.URL)
		_, _, err := provider.GeneratePoem(context.Background(), ai.GenerateRequest{
			Topic:    "rain",
			Language: "ur",
			Length:   "short",
		})
		var pErr *ai.ProviderError
		if !errors.As(err, &pErr) || pErr.Code != "AI_INVALID_OUTPUT" {
			t.Fatalf("expected AI_INVALID_OUTPUT for script mismatch, got %v", err)
		}
	})
}
