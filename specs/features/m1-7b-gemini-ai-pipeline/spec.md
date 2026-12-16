# M1-7b — Async Gemini AI Pipeline API

## Assumptions
- **No new SQL migration:** `ai_jobs` and `poem_ai_analyses` tables and indexes (`idx_ai_jobs_user_recent`, `idx_ai_jobs_active_lock`) already exist in `apps/api/db/migrations/000001_init.up.sql`.
- **Zero new Go dependencies:** The Gemini adapter calls Google's `generateContent` REST endpoint (`https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent`) using Go stdlib `net/http` with API key passed in header `x-goog-api-key` (never in URL query string, never logged).
- **Race-free single active-job lock without schema change:** Because `idx_ai_jobs_active_lock` in `000001_init.up.sql` is a non-unique partial index, job submission acquires `pg_advisory_xact_lock(hashtext(user_id::text))` inside the SQL transaction before checking `EXISTS (SELECT 1 FROM ai_jobs WHERE user_id = $1 AND status IN ('queued', 'processing'))` and inserting the new `queued` row. This guarantees at most 1 active job per user under concurrent requests with zero schema changes.
- **Daily quota window:** Redis keys `ai:quota:analysis:{userId}:{YYYY-MM-DD}` (`<= 10/day`) and `ai:quota:generate:{userId}:{YYYY-MM-DD}` (`<= 5/day`) use UTC calendar dates with TTL set to next UTC midnight (`EXPIREAT`). Quota is incremented atomically via Lua script only after passing the active-job lock and decremented on rollback if DB insert or `asynq` enqueue fails.
- **Graceful local dev without `GEMINI_API_KEY`:** `cmd/worker` still boots when `GEMINI_API_KEY` is empty (matching `docker-compose.yml` default), and executing an AI task without a key fails immediately with `asynq.SkipRetry`, marks `ai_jobs.status = 'failed'` with `error_code = 'AI_PROVIDER_UNAVAILABLE'` and a safe user message, and publishes the SSE completion event.
- **Strict Parking Lot guardrail:** Validated literary analysis schema (`{ form, style, themes[], rhymeScheme, meter, stanzaPattern, insights }`) strictly excludes any AI authenticity / AI-detector score or field (deferred in `docs/DEFERRED.md`).

## Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| R1 | **`AIProvider` Interface & Gemini Adapter** | `internal/ai` defines `AIProvider` (`AnalyzePoem(ctx, AnalysisRequest) (AnalysisOutput, Usage, error)` and `GeneratePoem(ctx, GenerateRequest) (GenerateOutput, Usage, error)`). `GeminiProvider` calls Gemini REST with `30s` context timeout, `responseMimeType: "application/json"`, strict JSON response schema, `x-goog-api-key` header, configurable base URL for `httptest.Server` testing, and strict Go-side output validation rejecting malformed JSON, empty required fields, out-of-range lengths, or wrong language. |
| R2 | **Poem Analysis Endpoint (`POST /api/v1/poems/{poemId}/ai-analysis`)** | `VerifiedAuth`. Enforces visibility/IDOR: missing, hidden, bidirectionally blocked, or non-owner `draft`/`archived` poem returns `404 NOT_FOUND`. If a fresh `poem_ai_analyses` row (`is_stale = FALSE`) exists, returns `200 OK` immediately with `{ data: { cached: true, analysis: PoemAIAnalysisDTO } }` consuming **0 quota**, **0 active lock**, and **0 Gemini calls**. Otherwise (missing or `is_stale = TRUE`), enforces single active-job lock (`409 AI_JOB_IN_PROGRESS`) and `10/day` quota (`429 AI_QUOTA_EXCEEDED` + `Retry-After` seconds to UTC midnight), inserts `ai_jobs` (`status='queued'`, `job_type='analysis'`), enqueues `ai:analysis`, and returns `202 Accepted` with `{ data: { cached: false, job: AIJobDTO } }`. |
| R3 | **Draft Generation Endpoint (`POST /api/v1/ai/generate`)** | `VerifiedAuth`. Validates `topic` (trimmed 3–300 chars), `language` (active code in `languages`), optional `style` (<= 60 chars), optional `mood` (<= 60 chars), optional `length` (`short\|medium\|long`, default `medium`) -> `422 VALIDATION_ERROR` with `fields` on invalid input. Enforces single active-job lock (`409 AI_JOB_IN_PROGRESS`) and `5/day` quota (`429 AI_QUOTA_EXCEEDED` + `Retry-After`), inserts `ai_jobs` (`status='queued'`, `job_type='generate'`, `poem_id=NULL`), enqueues `ai:generate`, and returns `202 Accepted` with `{ data: AIJobDTO }`. |
| R4 | **Job Polling & History (`GET /api/v1/ai/jobs/{jobId}`, `GET /api/v1/ai/jobs`)** | `Auth` + `RateLimitRead`. `GET /ai/jobs/{jobId}` is strictly **owner-only** (`id = jobId AND user_id = actorID`; returns `404 NOT_FOUND` for missing or another user's job). `GET /ai/jobs` returns cursor-paginated (`?limit=20&cursor=`, max 50, ordered `(created_at DESC, id DESC)`) caller jobs plus `quota: { analysis: { used, limit, remaining, resetsAt }, generate: { used, limit, remaining, resetsAt } }`. Never exposes raw prompts, stack traces, or API keys. |
| R5 | **Worker Execution, Retries & DLQ** | `asynq` tasks `ai:analysis` and `ai:generate` run with `MaxRetry(3)` and exact exponential backoff `5s, 20s, 60s` (`RetryDelayFunc` in `cmd/worker`) and `30s` Gemini timeout. On start, updates `status='processing'` and increments `attempts`. On success, atomically updates `ai_jobs` (`status='completed'`, `result_payload`, `prompt_tokens`, `completion_tokens`, `completed_at=NOW()`) and (for analysis) upserts `poem_ai_analyses` (`is_stale=FALSE`, `analyzed_at=NOW()`). On retryable error with retries remaining, returns error for retry; on final retry exhaustion or permanent error (`asynq.SkipRetry`), marks `status='failed'` with safe `error_code` + `error_message` and `completed_at=NOW()`, letting `asynq` archive to DLQ. |
| R6 | **Realtime SSE & Notification Emission** | On terminal job state (`completed` or `failed`), worker publishes `event: ai_job_completed` to Redis Pub/Sub `events:user:{userId}` with `{ jobId, jobType, status, poemId? }` (via `platform.SSEBroker`), and on `completed` emits an `ai_job_completed` notification via `notifications.Emitter` (respecting user's `ai_job_completed` preference). |
| R7 | **Fault-Injection & Security Tests** | Automated `testcontainers-go` Postgres + Redis + `httptest.Server` / fake `AIProvider` tests prove: cached `200` short-circuit (0 quota), stale re-analysis `202`, `10/day` & `5/day` quota limits with `Retry-After`, concurrent `409 AI_JOB_IN_PROGRESS`, IDOR `404` on `/ai/jobs/{id}` and draft/blocked poems, Gemini timeout / malformed JSON / 5xx retries (`5s/20s/60s`) -> DLQ `status='failed'` with safe message, and live SSE `ai_job_completed` delivery. |

## Non-Goals
- No frontend AI Analysis panel, AI Draft drawer, or SSE client hook (covered in M1-7c).
- No synchronous Gemini calls inside HTTP handlers.
- No AI authenticity / AI-generated poem detection (explicitly deferred in `docs/DEFERRED.md`).
- No exposing `GEMINI_API_KEY` outside `cmd/worker`.

## Ordered Implementation Plan
1. **SQL Queries & `sqlc`:** Create `apps/api/db/queries/ai.sql` with queries for `GetFreshPoemAIAnalysis`, `HasActiveAIJob`, `InsertAIJob`, `GetAIJobByIDForUser`, `ListAIJobsByUser` (keyset cursor), `MarkAIJobProcessing`, `CompleteAIJob`, `FailAIJob`, `UpsertPoemAIAnalysis`, `GetPoemForAIAnalysis` (poem + author + block/hidden check). Run `sqlc generate`.
2. **Platform Task Enqueue & Worker Config:**
   - Update `apps/api/internal/platform/tasks.go`: add `TaskTypeAIAnalysis = "ai:analysis"`, `TaskTypeAIGenerate = "ai:generate"`, `AIJobTaskPayload{JobID uuid.UUID}`, `EnqueueAIAnalysis` / `EnqueueAIGenerate` on `TaskEnqueuer` & `AsynqEnqueuer` (`MaxRetry(3)`, `Timeout(45*time.Second)` so inner 30s Gemini call + DB write finishes cleanly), and `AIJobHandler` fields on `WorkerHandlers`.
   - Update `apps/api/cmd/worker/main.go`: add `RetryDelayFunc` returning `5s` (n=1), `20s` (n=2), `60s` (n=3) for AI tasks (default backoff for other tasks), connect `redisClient` + `SSEBroker` + `notifications.Service` + `ai.NewGeminiProvider(cfg.GeminiAPIKey, cfg.GeminiModel)` + `ai.NewWorker(...)`.
3. **AI Domain Package (`apps/api/internal/ai/`):**
   - `provider.go`: `AIProvider` interface, typed request/response structs (`AnalysisResult`, `GeneratedDraft`, `TokenUsage`), strict validator functions, and `GeminiProvider` stdlib HTTP adapter (30s timeout, structured JSON schema, error classification into retryable vs permanent).
   - `quota.go`: Redis UTC daily quota checker/incrementer/decrementer (`ai:quota:analysis:{userId}:{YYYY-MM-DD}`, `ai:quota:generate:{userId}:{YYYY-MM-DD}`, `Retry-After` computation, `GetQuotaSummary`).
   - `service.go`: `Service` (`RequestPoemAnalysis`, `RequestDraftGeneration`, `GetJob`, `ListJobs`), advisory-lock active-job check, cached analysis short-circuit, cursor encode/decode.
   - `worker.go`: `Worker` (`HandleAnalysisTask`, `HandleGenerateTask`), attempt tracking, transactional `poem_ai_analyses` upsert, safe failure persistence, SSE `ai_job_completed` publish + `notifications.Emitter` call.
   - `handler.go`: Huma v2 registration for `POST /poems/{poemId}/ai-analysis` (supporting `200` cached / `202` queued), `POST /ai/generate`, `GET /ai/jobs/{jobId}`, `GET /ai/jobs`.
4. **API Server & Docs Wiring:**
   - Wire `ai.Service` in `apps/api/cmd/api/main.go` (live router + `exportOpenAPI`).
   - Run `make gen` to regenerate `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
   - Update `specs/codebase-map.md` (add `internal/ai/` to `apps/api/` entry) and `specs/roadmap.md` (`[x]` on M1-7b after passing).
5. **Tests (`apps/api/internal/ai/ai_test.go`, `apps/api/internal/ai/provider_test.go`):**
   - Unit tests for `GeminiProvider` (mock `httptest.Server`: valid JSON, malformed JSON, missing fields, 30s timeout, 429/500 retryable, 400 permanent, missing API key, header auth check) and `RetryDelayFunc` (`5s/20s/60s`).
   - Integration tests (`testcontainers-go` Postgres + Redis) covering R2–R7.

## Verification Checklist
- **Targeted iteration checks:**
  - `go test -race -v ./internal/ai/...`
  - `go test -race -v ./internal/platform -run TestTask`
- **Codegen check:** `make gen` produces clean `openapi.yaml` and `packages/api-client` with zero uncommitted drift.
- **Final gate command:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`).
- **Runtime / MCP smoke check:** **Not warranted** (pure Go API/worker slice; full UI + SSE + AI smoke check runs in M1-7c).
- **Minimal manual checks:**
  - Verify `POST /poems/{id}/ai-analysis` returns `202` on first call, worker writes `poem_ai_analyses`, second call returns `200` with `cached: true` and unchanged daily quota, and editing the poem (`PATCH /poems/{id}`) marks `isStale: true` so the next call returns `202`.
