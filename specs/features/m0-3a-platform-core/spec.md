# M0-3a — Platform Core, Custom Error Envelope, Ops & CLI

## 1. Requirements & Non-Goals

| ID | Requirement & Measurable Pass/Fail Criteria |
| --- | --- |
| **R1** | **Config & Fail-Fast Validation (`internal/platform/config.go`):** Loads all backend env vars from `.env.example`. Startup fails with a descriptive error if: `APP_ENV` not in `{development, staging, production}`, `len(JWT_ACCESS_SECRET) < 32`, `APP_ENV != development && !COOKIE_SECURE`, `DATABASE_URL` or `REDIS_URL` empty, `API_PORT` invalid, or `MAIL_PROVIDER` invalid/missing required `SMTP_ADDR` or `RESEND_API_KEY`. |
| **R2** | **Datastore, S3 & Mail Adapters (`db.go`, `redis.go`, `s3.go`, `mail.go`):** `NewDBPool` returns `*pgxpool.Pool` verified by ping. `NewRedisClient` parses `REDIS_URL` (`go-redis/v9`) and verifies by ping. `S3Client` (`aws-sdk-go-v2/service/s3`, `UsePathStyle=true` when `S3_ENDPOINT != ""`) exposes `PresignPutObject`, `GetObjectRange(ctx, key, 0, 511)`, and `DeleteObject`. `EmailSender` interface provides `SMTPSender` (`net/smtp` for Mailpit) and `ResendSender` (HTTP POST to Resend API), selected by `MAIL_PROVIDER`. |
| **R3** | **Custom Huma Error Envelope (`apperror.go`):** Overrides `huma.NewError` / `huma.NewErrorWithContext` so all Huma validation (`422`), decode (`400`), routing, and domain errors serialize strictly to `{"error":{"code","message","fields"?,"requestId"}}` (never RFC 9457 `ProblemDetails`). Maps Huma field validation errors into `fields: {"<field>": ["<msg>"]}` with `code: "VALIDATION_ERROR"`. Includes constructors for all codes in `specs/api-contract.md §11` (with `Retry-After` header support on `429`), and masks unexpected errors to generic `500 INTERNAL_ERROR`. |
| **R4** | **Middleware, Logging & Metrics (`logger.go`, `middleware.go`, `metrics.go`):** Structured JSON `slog` logger emitting `method`, `path`, `status`, `duration_ms`, `request_id`, `remote_ip` (never logging `Authorization`, `Cookie`, passwords, tokens, or secrets). `X-Request-ID` preserves valid incoming header (`<= 64` printable ASCII) or generates UUIDv7 and echoes it in response headers + error envelopes. Strict `ALLOWED_ORIGINS` CORS allowlist (with `OPTIONS` `204` preflight). Security headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`). `1 MB` request body cap on `/api/v1/*` returning standard error envelope. Panic recovery returning `500 INTERNAL_ERROR` without stack traces. Dedicated `prometheus.Registry` recording `qafia_http_requests_total` and `qafia_http_request_duration_seconds`. |
| **R5** | **Ops & Languages Endpoints (`server.go`):** `GET /healthz` -> `200 {"status":"ok"}`. `GET /readyz` -> pings Postgres + Redis with 2s timeout, returning `200 {"status":"ok","checks":{"postgres":"ok","redis":"ok"}}` or `503` error envelope (`SERVICE_UNAVAILABLE`) on failure. `GET /metrics` -> `200` Prometheus text exposition (unauthenticated on API port; reverse-proxy/Admin-gated in M2). `GET /api/v1/languages` -> Huma-registered endpoint returning `200 {"data":[{"code","name","nativeName","direction"}]}` ordered by `sort_order` via `sqlc` `ListActiveLanguages`. |
| **R6** | **CLI Flags & `Makefile` (`cmd/api/main.go`, `db/queries/admin.sql`, `Makefile`):** `cmd/api --export-openapi <path>` exports OpenAPI 3.1 YAML cleanly (LF endings) without requiring live DB/Redis or runtime env vars. `cmd/api --promote-admin <email>` connects to `DATABASE_URL`, promotes an existing `email_verified = TRUE` user to `role = 'admin'` via `sqlc`, and exits non-zero if the user does not exist or is unverified. `Makefile` `promote-admin` target delegates to `cmd/api --promote-admin $(EMAIL)`. |
| **R7** | **Verification Gate:** `make check` passes (`golangci-lint`, `govulncheck`, Go unit + `testcontainers-go` Postgres & Redis integration tests, plus existing Web checks). |

### Non-Goals
- Auth endpoints, JWT issuance, refresh cookies, or Redis rate limiting (M1).
- `asynq` worker queues/handlers (M1) or SSE event hub (M1).
- `make gen` OpenAPI TypeScript codegen, `@qafia/api-client`, and React Web shell `/terms`/`/privacy` (split into **M0-3b**).
- Database schema migrations (all required tables/columns already exist from M0-2).

---

## 2. Ordered Implementation Plan

1. **Dependencies (`apps/api/go.mod`):** Add approved Go modules:
   - `github.com/redis/go-redis/v9`
   - `github.com/aws/aws-sdk-go-v2/config`, `github.com/aws/aws-sdk-go-v2/credentials`, `github.com/aws/aws-sdk-go-v2/service/s3`
   - `github.com/prometheus/client_golang`
   - `github.com/testcontainers/testcontainers-go/modules/redis`
2. **Admin Promotion Query (`apps/api/db/queries/admin.sql` + `sqlc generate`):**
   - Add `GetUserByEmailForPromotion :one` (case-insensitive email lookup returning `id, email, username, role, email_verified`) and `PromoteUserToAdmin :one` (`UPDATE users SET role = 'admin', updated_at = NOW() WHERE id = $1 AND email_verified = TRUE RETURNING id, email, username, role`).
   - Run `sqlc generate` in `apps/api` to regenerate `apps/api/internal/db/`.
3. **Platform Core Package (`apps/api/internal/platform/`):**
   - `config.go`: `Config` struct, `LoadConfig()`, fail-fast `Validate()`.
   - `apperror.go`: `ErrorResponse` / `ErrorDetail`, `InitHumaErrors()`, error constructors (`specs/api-contract.md §11`), `WriteJSONError()` helper for non-Huma middleware errors.
   - `logger.go`: JSON `slog.Logger` + sanitized HTTP access-log middleware.
   - `metrics.go`: Custom `prometheus.Registry`, HTTP counter/histogram, `/metrics` handler + route-label middleware.
   - `middleware.go`: `RequestID` (UUIDv7 + context key), `SecurityHeaders`, `CORS`, `BodyLimit(1<<20)`, `Recoverer`.
   - `db.go`: `NewDBPool(ctx, databaseURL)`.
   - `redis.go`: `NewRedisClient(ctx, redisURL)`.
   - `s3.go`: `S3Client` interface + `aws-sdk-go-v2` MinIO/S3 implementation (`PresignPutObject`, `GetObjectRange`, `DeleteObject`).
   - `mail.go`: `EmailSender` interface, `SMTPSender`, `ResendSender`, `NewEmailSender(cfg)`.
   - `server.go`: `Dependencies` struct, `NewRouter(deps)` wiring chi middleware, Huma v2 API (`OpenAPI 3.1`, custom error envelope, `/api/v1` base), `/healthz`, `/readyz`, `/metrics`, and `GET /api/v1/languages`; plus `ExportOpenAPIYAML()` helper using zero-infra noop router.
4. **API Entrypoint (`apps/api/cmd/api/main.go`):**
   - Parse `--export-openapi` and `--promote-admin` CLI flags before normal server boot.
   - Normal boot: load/validate config, init `slog`, connect Postgres + Redis + S3, start HTTP server with graceful shutdown (`SIGINT`/`SIGTERM`).
5. **Makefile (`Makefile`):**
   - Replace `promote-admin` stub with real invocation validating `EMAIL` and running `cd apps/api && go run ./cmd/api --promote-admin $(EMAIL)`.
6. **Docs (`specs/codebase-map.md`):**
   - Add `internal/platform/` to the `apps/api/` entry files list.

---

## 3. Verification Checklist

### Unit Tests (`apps/api/internal/platform/*_test.go`)
- `config_test.go`: Valid dev & prod configs pass; `< 32`-byte `JWT_ACCESS_SECRET` fails; `APP_ENV=production` with `COOKIE_SECURE=false` fails; empty `DATABASE_URL` or `REDIS_URL` fails; invalid `MAIL_PROVIDER` or missing provider credentials fail.
- `apperror_test.go`: Huma 422 validation error returns `{"error":{"code":"VALIDATION_ERROR","message":...,"fields":...,"requestId":...}}` with zero RFC 9457 keys; `RateLimited` emits `429` + `Retry-After` header; `Internal` masks raw errors to generic message.
- `middleware_test.go`: `X-Request-ID` generates UUIDv7 when absent and preserves valid header; CORS allows listed origin, handles `OPTIONS` `204`, omits allow-origin for unlisted origin; security headers present on all responses; `> 1 MB` request body rejected with standard error envelope; panic recovery returns `500 INTERNAL_ERROR` with `requestId` and no stack trace; access log never prints `Authorization` or `Cookie` values.
- `mail_test.go`: `ResendSender` posts expected JSON + `Bearer` auth to `httptest` server and surfaces HTTP errors; `SMTPSender` delivers email to an in-process mock SMTP TCP listener.
- `s3_test.go`: `PresignPutObject` returns path-style signed URL; `GetObjectRange` sends `Range: bytes=0-511` to `httptest` mock; `DeleteObject` sends `DELETE`.

### Integration Tests (`apps/api/internal/platform/server_test.go` & `apps/api/cmd/api/main_test.go`)
- Uses `testcontainers-go` (`postgres:16-alpine` with M0-2 migrations applied + `redis:7-alpine`):
  - `GET /healthz` returns `200 {"status":"ok"}`.
  - `GET /readyz` returns `200` when Postgres and Redis are healthy; returns `503` standard error envelope when Redis or Postgres is closed.
  - `GET /metrics` returns `200` containing `qafia_http_requests_total` and `qafia_http_request_duration_seconds`.
  - `GET /api/v1/languages` returns `200 {"data":[...]}` with all 5 seeded active languages (`en`, `ur`, `tr`, `bn`, `ar`) in `sort_order`.
  - Invalid route/query triggers custom error envelope with matching `X-Request-ID` header and body `error.requestId`.
  - `--export-openapi` writes valid OpenAPI 3.1 YAML containing `/api/v1/languages` with no DB/Redis env vars set.
  - `--promote-admin` promotes a verified user to `role = 'admin'`, rejects an unverified user, and rejects an unknown email.

### Full Gate & Manual Check
- Run `make check` (report real output; note Windows `-race` / `gcc` check per `specs/lessons.md`).
- Manual sanity check: verify `go run ./cmd/api --export-openapi` runs offline cleanly.
