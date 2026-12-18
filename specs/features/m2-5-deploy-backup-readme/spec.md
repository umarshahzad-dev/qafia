# M2-5 — Free-Tier Live Deployment, Backup/Restore Drill & Benchmark `README.md`

## 1. Assumptions, Requirements & Non-Goals

### Locked Assumptions & Decisions
- **Scope (`1A`):** Repo-side production deploy configs, minimal runtime hardening, verified local production build + Docker `pg_dump`/restore drill, `docs/DEPLOYMENT.md` runbook, and portfolio-grade `README.md` (no live cloud account credentials or external provisioning in this session).
- **Primary Free-Tier Pair (`2A`):** Render Blueprint (`render.yaml`, Docker Web Service with opt-in `EMBED_WORKER=true` for \$0 free tier) + Cloudflare Pages (`apps/web/public/_redirects` & `_headers`), with Neon/Supabase Postgres, Redis Cloud (30MB), Cloudflare R2 / Supabase S3, and Resend documented in `docs/DEPLOYMENT.md`.
- **Cross-Site Cookie Strategy (`3A`):** Opt-in `COOKIE_SAMESITE` (`lax` default; `none` permitted only when `COOKIE_SECURE=true`) so `*.pages.dev` -> `*.onrender.com` refresh cookies work while keeping SSE `/events/stream` direct and enforcing existing `X-Requested-With: QafiaWeb` + `ALLOWED_ORIGINS` CSRF protection.
- **Makefile Approval (`4A`):** User approved adding `backup-drill` to `Makefile` invoking `scripts/backup-restore-drill.sh`.
- **Worker Mode Guardrail:** `EMBED_WORKER=true` is strictly opt-in for single-container free tiers; default remains `false` in Docker Compose and multi-replica production deployments (where `cmd/worker` runs separately).
- **Factual `README.md`:** Include only freshly measured numbers from this repository/session; zero placeholder badges, zero fabricated live URLs, and zero unverified claims.
- **No Browser/MCP Check Needed:** Pure infra/ops/docs + small API config hardening with zero UI changes; eligible for `/spec-build --closeout`.

### Requirements (`R1..R4`)

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **Production Runtime & Config Hardening** | - `platform.LoadConfig` falls back from `API_PORT` to `PORT` when `API_PORT` is empty (Render/PaaS compatibility), still failing fast on invalid/missing port.<br>- `platform.LoadConfig` parses `COOKIE_SAMESITE` (`lax` default; accepts `lax` or `none`, case-insensitive; rejects `none` when `COOKIE_SECURE=false`; rejects unknown values). `apps/api/internal/auth/handler.go` applies `cfg.CookieSameSite` on both `buildRefreshCookie` and `buildClearRefreshCookie`.<br>- `platform.LoadConfig` parses `EMBED_WORKER` (`false` default). When `true`, `Validate()` enforces worker invariants (`APP_BASE_URL`, `S3_BUCKET`, `S3_REGION`, valid `MAIL_FROM`), and `cmd/api` starts & gracefully shuts down the shared `asynq` server/scheduler alongside HTTP shutdown (`SIGINT`/`SIGTERM`). `cmd/worker` reuses the same shared runner without behavior change.<br>- `platform.NewDBPool` preserves `MaxConns >= 25` by default, while honoring an explicit `pool_max_conns=` query parameter in `DATABASE_URL` when set (e.g., free-tier pool limits).<br>- Unit tests cover `PORT` fallback, `COOKIE_SAMESITE` validation & cookie output, `EMBED_WORKER` validation, `pool_max_conns` override vs default, and `rediss://` URL parsing. |
| **R2** | **Free-Tier Deploy Configs, SPA Routing & Runbook** | - Reorder `apps/api/Dockerfile` stages so `api` is the final/default stage (keeping named `AS worker` and `AS api` targets intact for `docker-compose.yml`), running as non-root user (`qafia`). Verify both `docker build --target api` and `docker build --target worker` (and default `docker build`) succeed.<br>- Add root `render.yaml` Blueprint for the Qafia Go API Docker Web Service (`dockerfilePath: ./apps/api/Dockerfile`, `dockerContext: ./apps/api`, `healthCheckPath: /healthz`, `plan: free`, `EMBED_WORKER=true`, `COOKIE_SECURE=true`, `COOKIE_SAMESITE=none`, `APP_ENV=production`, and `sync: false` placeholders for all secrets/managed datastore URLs—zero real secrets).<br>- Add Cloudflare Pages static config files `apps/web/public/_redirects` (`/* /index.html 200`) and `apps/web/public/_headers` (defensive security headers + immutable asset caching). Verify `pnpm --filter web build` succeeds and emits both files into `apps/web/dist/`.<br>- Update `.env.example` with optional `COOKIE_SAMESITE=lax` and `EMBED_WORKER=false`.<br>- Write `docs/DEPLOYMENT.md` covering free-tier architecture, step-by-step Render + Cloudflare Pages + Neon/Supabase + Redis Cloud + R2/Supabase S3 + Resend + Google OAuth env wiring, `promote-admin` out-of-band bootstrap, `EMBED_WORKER=true` vs separate worker guidance, recorded backup/restore drill report, and Git-SHA rollback procedure. |
| **R3** | **Verified `pg_dump` / `pg_restore` Drill** | - Add POSIX-compatible `scripts/backup-restore-drill.sh` (LF line endings) and `backup-drill` target in `Makefile`.<br>- Drill executes cleanly via Docker (`postgres:16-alpine` containers; no local Postgres binaries required): dumps live Docker Compose `postgres` DB (`pg_dump --format=custom`), boots ephemeral scratch `postgres:16-alpine` container, restores with `pg_restore --no-owner --no-privileges --exit-on-error`, asserts `pg_trgm` extension exists, `schema_migrations` version & `dirty=false` match source, exact row-count parity holds across all core tables (`languages`, `users`, `poems`, `hashtags`, `poem_hashtags`, `follows`, `blocks`, `poem_likes`, `comments`, `reposts`, `collections`, `reports`, `admin_audit_logs`), and a live `search_vector @@ plainto_tsquery('simple', ...)` query succeeds with matching count.<br>- Cleanup `trap` always removes the scratch container and temp dump file on success or failure.<br>- Execute `make backup-drill` against the running Docker Compose Postgres during `/spec-build` and record real dump size, timings, and parity output in `docs/DEPLOYMENT.md` and `README.md`. |
| **R4** | **Factual Portfolio `README.md`** | - Create root `README.md` containing: concise project overview (5 languages: `en`, `ur`, `tr`, `bn`, `ar`), Mermaid architecture diagram (`flowchart LR`), locked tech stack table, quickstart & operational commands (`make up`, `make gen`, `make check`, `make e2e`, `make bench`, `make backup-drill`, `make promote-admin`), security highlights, link to `docs/DEPLOYMENT.md`, and strictly factual measured benchmark tables:<br>  1. 5-language prosody corpus precision/recall/F1 (freshly measured via `go test -v -run TestProsodyCorpusEvaluation ./internal/prosody`)<br>  2. 60-query multilingual search precision/recall/F1/MRR lift (from `benchmarks/search-eval.md`)<br>  3. 100k-poem `k6` & `EXPLAIN (ANALYZE, BUFFERS)` SLA results (from `benchmarks/results.md`)<br>  4. Verified `pg_dump`/`pg_restore` drill metrics from R3.<br>- Zero placeholder badges, zero fabricated live URLs, and explicit note that `EMBED_WORKER=true` is opt-in for single-container free tiers (`false` default in Compose/multi-replica). |

### Non-Goals
- No live cloud provisioning or committing cloud credentials/tokens.
- No Terraform, Kubernetes, Helm, or CI auto-deploy pipeline changes (`.github/workflows/ci.yml` untouched).
- No SQL migrations, OpenAPI route/schema edits, or `packages/api-client` changes.
- No `apps/web/src/` UI changes and zero `docs/DEFERRED.md` features.

---

## 2. Ordered Implementation Plan

1. **Runtime Config & Pool Hardening (`R1`)**
   - `apps/api/internal/platform/config.go` — Add `CookieSameSite http.SameSite` (parsed from `COOKIE_SAMESITE`, default `lax`) and `EmbedWorker bool` (parsed from `EMBED_WORKER`, default `false`); fall back `API_PORT` to `PORT`; enforce `COOKIE_SECURE=true` when `COOKIE_SAMESITE=none`; run worker-required field checks inside `Validate()` when `EmbedWorker` is `true`.
   - `apps/api/internal/platform/config_test.go` — Add unit tests for `PORT` fallback, `COOKIE_SAMESITE` (`""`, `lax`, `none` + `COOKIE_SECURE=true|false`, invalid), `EMBED_WORKER=true` validation, and `rediss://` URL parsing.
   - `apps/api/internal/platform/db.go` + `apps/api/internal/platform/db_test.go` — Extract pure pool config builder honoring explicit `pool_max_conns=` in `DATABASE_URL` while keeping `MaxConns >= 25` default; add unit tests.
   - `apps/api/internal/auth/handler.go` + `apps/api/internal/auth/auth_test.go` — Pass `cfg.CookieSameSite` (defaulting `0` to `http.SameSiteLaxMode`) into `buildRefreshCookie` and `buildClearRefreshCookie`; add unit test verifying `SameSite=Lax` and `SameSite=None; Secure`.

2. **Shared Worker Runner & Opt-In `EMBED_WORKER` Wiring (`R1`)**
   - `apps/api/internal/workerapp/runner.go` (new) — Extract `asynq` server + scheduler + trending warmup wiring (`Start(ctx, cfg, pool, redisClient, s3Client, logger) (*Runner, error)` and `Shutdown()`) shared by both binaries.
   - `apps/api/cmd/worker/main.go` — Delegate server/scheduler lifecycle to `workerapp.Start` / `Shutdown` (preserving exact standalone worker behavior).
   - `apps/api/cmd/api/main.go` + `apps/api/cmd/api/main_test.go` — When `cfg.EmbedWorker` is `true`, initialize `EmailSender` and `workerapp.Start`, shutting down both HTTP server and embedded worker cleanly on signal.

3. **Free-Tier Deployment Configs & Container Hardening (`R2`)**
   - `apps/api/Dockerfile` — Move `worker` stage before `api` so `api` is the final default target (preserving `AS worker` and `AS api`), and run both runtime stages as non-root user `qafia`.
   - `render.yaml` (new) — Render Blueprint for free-tier Qafia API Web Service (`EMBED_WORKER=true`, `COOKIE_SAMESITE=none`, `COOKIE_SECURE=true`, `/healthz`, `sync: false` secrets).
   - `apps/web/public/_redirects` (new) & `apps/web/public/_headers` (new) — Cloudflare Pages SPA fallback (`/* /index.html 200`) and security/cache headers.
   - `.env.example` — Add `COOKIE_SAMESITE=lax` and `EMBED_WORKER=false` under Core Runtime with concise comments.

4. **Backup / Restore Drill Script & Makefile Target (`R3`)**
   - `scripts/backup-restore-drill.sh` (new, LF endings) — Docker-native `pg_dump -Fc` -> ephemeral scratch `postgres:16-alpine` -> `pg_restore --exit-on-error` -> extension, migration version, core-table row-count parity, and live FTS query verification with `trap` cleanup.
   - `Makefile` — Add `backup-drill` to `.PHONY` and target invoking `sh scripts/backup-restore-drill.sh`.

5. **Deployment Runbook, Benchmarks Collection & `README.md` (`R2`, `R3`, `R4`)**
   - Run `go test -v -run TestProsodyCorpusEvaluation ./internal/prosody` and `make backup-drill` (against Docker Compose `postgres`) to capture fresh real measurements.
   - `docs/DEPLOYMENT.md` (new) — Free-tier deployment guide, env matrix, `EMBED_WORKER` vs dedicated worker tradeoffs, admin promotion, rollback procedure, and recorded backup/restore drill output.
   - `README.md` (new) — Strictly factual project overview, Mermaid architecture diagram, tech stack, quickstart/ops commands, measured prosody/search/`k6`/backup-drill tables, and runbook links.

6. **Authoritative Spec Sync**
   - `specs/architecture.md` — Add `COOKIE_SAMESITE` and `EMBED_WORKER` to Section 5 env table and `make backup-drill` to Section 6.
   - `specs/codebase-map.md` — Add `render.yaml`, `README.md`, `docs/DEPLOYMENT.md`, `scripts/backup-restore-drill.sh`, and `internal/workerapp/`.
   - *(No changes to `specs/data-model.md`, `specs/api-contract.md`, or `specs/ui-ux.md`.)*

---

## 3. Verification Checklist

- **Targeted Iteration Checks:**
  - `cd apps/api && go test -race ./internal/platform ./internal/auth ./cmd/api ./internal/workerapp`
  - `cd apps/api && go test -v -run TestProsodyCorpusEvaluation ./internal/prosody`
  - `pnpm --filter web build` (confirm `apps/web/dist/_redirects` and `apps/web/dist/_headers` emitted)
  - `docker build -f apps/api/Dockerfile apps/api` and `docker build --target worker -f apps/api/Dockerfile apps/api`
  - `make up` (if stack not already running) followed by `make backup-drill` (confirm exit `0`, zero errors, row-count parity, and scratch container removed afterward via `docker ps -a`)
- **Final Verification Gate:**
  - `GOFLAGS='-p=2' make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome check`, `typecheck`, `vitest`, `pnpm audit`)
- **Runtime / MCP Smoke Check:**
  - **Not warranted** — M2-5 contains zero web UI or visual route changes (infra/ops/docs + small API config hardening only). **Eligible for `/spec-build --closeout`.**
- **Minimal Manual Checks:**
  - None required locally (optional later: push branch and test Render Blueprint import + Cloudflare Pages build once you connect personal cloud accounts).
