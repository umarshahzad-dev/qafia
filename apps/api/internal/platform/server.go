package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
)

const (
	maxAPIBodyBytes = 1 << 20 // 1 MB
	readyzTimeout   = 2 * time.Second
)

// Pinger checks liveliness of a backing dependency.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RedisPinger adapts *redis.Client to Pinger.
type RedisPinger struct {
	Client *redis.Client
}

// Ping verifies Redis connectivity.
func (r RedisPinger) Ping(ctx context.Context) error {
	return r.Client.Ping(ctx).Err()
}

// Dependencies bundles runtime dependencies required to build the HTTP router.
type Dependencies struct {
	Config      Config
	Logger      *slog.Logger
	DB          Pinger
	Redis       Pinger
	Queries     db.Querier
	Metrics     *Metrics
	RateLimiter *RateLimiter
	RegisterV1    func(v1 *huma.Group)
	RegisterRawV1 func(r chi.Router)
}

// LanguageDTO represents an active supported language in API responses.
type LanguageDTO struct {
	Code       string `json:"code" doc:"ISO 639-1 language code"`
	Name       string `json:"name" doc:"English language name"`
	NativeName string `json:"nativeName" doc:"Native script language name"`
	Direction  string `json:"direction" enum:"ltr,rtl" doc:"Script reading direction"`
}

// ListLanguagesOutput wraps the active languages list response.
type ListLanguagesOutput struct {
	Body struct {
		Data []LanguageDTO `json:"data"`
	}
}

// NewRouter builds the HTTP router with global middleware, ops endpoints, and Huma v2 API.
func NewRouter(deps Dependencies) http.Handler {
	_, handler := buildRouterAndAPI(deps)
	return handler
}

func buildRouterAndAPI(deps Dependencies) (huma.API, http.Handler) {
	InitHumaErrors()

	logger := deps.Logger
	if logger == nil {
		logger = NewLogger(nil)
	}
	metrics := deps.Metrics
	if metrics == nil {
		metrics = NewMetrics()
	}

	router := chi.NewRouter()
	router.Use(RequestID)
	router.Use(Recoverer(logger))
	router.Use(SecurityHeaders)
	router.Use(CORS(deps.Config.AllowedOrigins))
	router.Use(AccessLogMiddleware(logger))
	router.Use(metrics.Middleware())
	router.Use(apiV1BodyLimit(maxAPIBodyBytes))

	notFoundHandler := func(w http.ResponseWriter, r *http.Request) {
		WriteJSONError(w, r, http.StatusNotFound, CodeNotFound, "Route not found.")
	}
	methodNotAllowedHandler := func(w http.ResponseWriter, r *http.Request) {
		WriteJSONError(w, r, http.StatusMethodNotAllowed, CodeBadRequest, "Method not allowed.")
	}
	router.NotFound(notFoundHandler)
	router.MethodNotAllowed(methodNotAllowedHandler)

	router.Get("/healthz", handleHealthz)
	router.Get("/readyz", handleReadyz(deps.DB, deps.Redis, logger))
	router.Handle("/metrics", metrics.Handler())

	apiCfg := huma.DefaultConfig("Qafia API", "1.0.0")
	apiCfg.Info.Description = "Multilingual poetry social platform API"
	apiCfg.Transformers = append(apiCfg.Transformers, func(ctx huma.Context, _ string, v any) (any, error) {
		if errResp, ok := v.(*ErrorResponse); ok && errResp != nil && errResp.ErrorBody.RequestID == "" {
			reqID := RequestIDFromContext(ctx.Context())
			if reqID == "" {
				reqID = ctx.Header(HeaderRequestID)
			}
			return errResp.WithRequestID(reqID), nil
		}
		return v, nil
	})

	api := humachi.New(router, apiCfg)
	v1 := huma.NewGroup(api, "/api/v1")
	v1.UseSimpleModifier(func(op *huma.Operation) {
		if op.Tags == nil {
			op.Tags = []string{"v1"}
		}
	})

	registerLanguageOperations(v1, deps.Queries, deps.RateLimiter)
	if deps.RegisterV1 != nil {
		deps.RegisterV1(v1)
	}
	if deps.RegisterRawV1 != nil {
		router.Route("/api/v1", func(r chi.Router) {
			r.NotFound(notFoundHandler)
			r.MethodNotAllowed(methodNotAllowedHandler)
			deps.RegisterRawV1(r)
		})
	}

	return api, router
}

func apiV1BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	limit := BodyLimit(maxBytes)
	return func(next http.Handler) http.Handler {
		limitedNext := limit(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
				limitedNext.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ExportOpenAPIYAML generates the OpenAPI 3.1 YAML specification offline without live DB/Redis.
func ExportOpenAPIYAML(registerV1 ...func(v1 *huma.Group)) ([]byte, error) {
	var reg func(v1 *huma.Group)
	if len(registerV1) > 0 && registerV1[0] != nil {
		reg = func(v1 *huma.Group) {
			for _, fn := range registerV1 {
				if fn != nil {
					fn(v1)
				}
			}
		}
	}
	api, _ := buildRouterAndAPI(Dependencies{
		Config:     Config{AppEnv: "development"},
		RegisterV1: reg,
	})
	raw, err := api.OpenAPI().YAML()
	if err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), nil
}

func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
}

func handleReadyz(dbPinger, redisPinger Pinger, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyzTimeout)
		defer cancel()

		checks := map[string]string{
			"postgres": "ok",
			"redis":    "ok",
		}
		healthy := true

		if dbPinger == nil {
			checks["postgres"] = "unavailable"
			healthy = false
		} else if err := dbPinger.Ping(ctx); err != nil {
			checks["postgres"] = "error"
			healthy = false
			logger.Warn("readyz_check_failed", "dependency", "postgres", "error", err, "request_id", RequestIDFromContext(r.Context()))
		}

		if redisPinger == nil {
			checks["redis"] = "unavailable"
			healthy = false
		} else if err := redisPinger.Ping(ctx); err != nil {
			checks["redis"] = "error"
			healthy = false
			logger.Warn("readyz_check_failed", "dependency", "redis", "error", err, "request_id", RequestIDFromContext(r.Context()))
		}

		if !healthy {
			WriteJSONError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "One or more dependencies are unavailable.")
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok",
			"checks": checks,
		})
	}
}

func registerLanguageOperations(v1 *huma.Group, queries db.Querier, limiter *RateLimiter) {
	var middlewares huma.Middlewares
	if limiter != nil {
		middlewares = huma.Middlewares{
			limiter.HumaMiddleware(RateLimitRead, func(ctx huma.Context) string {
				return ClientIPFromAddr(ctx.RemoteAddr())
			}),
		}
	}

	huma.Register(v1, huma.Operation{
		OperationID: "list-languages",
		Method:      http.MethodGet,
		Path:        "/languages",
		Summary:     "List active supported languages",
		Description: "Returns active languages ordered by sort_order.",
		Tags:        []string{"Languages"},
		Middlewares: middlewares,
	}, func(ctx context.Context, _ *struct{}) (*ListLanguagesOutput, error) {
		if queries == nil {
			return nil, ServiceUnavailable("Database unavailable.")
		}
		rows, err := queries.ListActiveLanguages(ctx)
		if err != nil {
			return nil, Internal(err)
		}

		items := make([]LanguageDTO, 0, len(rows))
		for _, row := range rows {
			items = append(items, LanguageDTO{
				Code:       row.Code,
				Name:       row.Name,
				NativeName: row.NativeName,
				Direction:  row.Direction,
			})
		}

		out := &ListLanguagesOutput{}
		out.Body.Data = items
		return out, nil
	})
}
