# M2-3b — Scale Load Benchmarks (`k6` & `EXPLAIN ANALYZE`)

## Assumptions
- **Execution environment:** `k6` scripts run via `docker run ... grafana/k6` against the local Docker Compose stack (or a native `k6` binary on `PATH`), requiring zero new Go or npm dependencies.
- **Realistic rate-limited load:** Production Redis sliding-window rate limits (`60 req/min` per user/IP on reads, `10 req/15m` on auth) remain completely untouched. `cmd/bench` mints short-lived HS256 access JWTs for ~200 distinct active seeded users across all 5 languages (with real follows and blocks), enabling sustained concurrent load without tripping `429` or adding dev bypasses to `apps/api`.
- **Production safety guardrail:** `cmd/bench` refuses to run token export whenever `APP_ENV=production` (non-zero exit with explicit error).
- **CI boundary:** 100k-poem `k6` load runs execute on demand via `make bench` against Docker Compose, never inside `make check` / `go test -race ./...`; fast unit and small-scale `testcontainers-go` tests for `cmd/bench` run inside `make check`.
- **Pre-authorized conditional tuning:** Additive, backward-compatible SQL/index tuning (`000003_*.sql` + `discovery.sql` + `make gen` + `specs/data-model.md` sync) is pre-authorized **only if** baseline 100k-poem measurements miss the `For You` (`p95 < 100ms`) or `Search` (`p95 < 150ms`) SLAs or exhibit avoidable sequential scans.
- **No UI / MCP scope:** Pure CLI, SQL, and `k6` benchmark slice — browser/MCP smoke checks are not warranted; eligible for `/spec-build --closeout`.

## Requirements

| ID | Requirement | Pass / Fail Criterion |
| --- | --- | --- |
| **R1** | **`cmd/bench` `EXPLAIN (ANALYZE, BUFFERS)` Runner:** CLI (`apps/api/cmd/bench`, subcommand/mode `explain`) connects to `DATABASE_URL` (seeded with `>= 100,000` poems / `5,000` users via `cmd/seed`), runs `ANALYZE`, and executes parameterized `EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT)` against the real `discovery.sql` query shapes. | **Pass:** Prints execution time, planning time, buffer hits/reads, and plan scan summary for **gated** queries (`For You` hot page 1, `For You` hot page 2 cursor, `For You` lang-filtered, `SearchPoems` across `en`, `ur`, `tr` incl. `İ/ı`, `bn`, `ar` incl. diacritics, and `SearchUsers`) plus **informational** snapshots (`Following`, `Explore` popular/recent). Exits non-zero if any gated query performs an unexpected `Seq Scan` on `poems`, `follows`, or `blocks`, or if `poems` row count `< --min-poems` (default `100000`, overridable for tests). |
| **R2** | **`cmd/bench` Seeded JWT Pool Export:** Subcommand/mode `tokens` queries `N` (default `200`) distinct active seeded users balanced across `en`, `ur`, `tr`, `bn`, `ar`, signs standard HS256 access JWTs using `auth.SignAccessToken` + `JWT_ACCESS_SECRET`, and writes JSON to `--out` (default `benchmarks/k6/.tokens.json`, gitignored). | **Pass:** Refuses execution with non-zero exit if `APP_ENV=production` (case-insensitive) or `JWT_ACCESS_SECRET` `< 32` bytes. Output contains `N` valid tokens with `{ userId, username, primaryLanguage, token }` that authenticate cleanly against `GET /api/v1/auth/me` and `GET /api/v1/feeds/for-you`. Never logs raw tokens or `JWT_ACCESS_SECRET`. |
| **R3** | **`k6` Load Scripts & SLA Thresholds:** Add `benchmarks/k6/for-you.js`, `benchmarks/k6/search.js`, and `benchmarks/k6/queries.json` (curated multilingual queries covering `en`, `ur`, `tr` `İ/ı`, `bn`, `ar` diacritics, `type=poems` and `type=all`). Both scripts run a warmup phase followed by sustained concurrent authenticated load (default 20 VUs, 60s) cycling across the ~200 seeded user JWTs (plus an optional low-rate guest check `<= 50 req/min` in `for-you.js`). | **Pass:** Both scripts exit `0` against the 100k-poem Docker Compose stack with: (a) `For You` (`GET /api/v1/feeds/for-you`, page 1 + cursor page 2 + optional `?language=`): `http_req_failed < 0.01`, `0` responses with status `429` or `>= 500`, `http_req_duration p(95) < 100ms`; (b) `Search` (`GET /api/v1/search`, all 5 languages, `type=poems` and `type=all`): `http_req_failed < 0.01`, `0` responses with status `429` or `>= 500`, `http_req_duration p(95) < 150ms`. |
| **R4** | **Conditional Backward-Compatible Query / Index Tuning:** If baseline 100k-poem `EXPLAIN` or `k6` runs fail R1 or R3, optimize `apps/api/db/queries/discovery.sql` and/or add forward-only additive migration `apps/api/db/migrations/000003_discovery_benchmark_indexes.up.sql` (plus matching `.down.sql`), run `make gen`, and sync `specs/data-model.md`. | **Pass:** All `internal/discovery` unit/integration tests continue passing unchanged; re-run of R1 + R3 on the 100k dataset meets `< 100ms` (`For You`) and `< 150ms` (`Search`) `p95` targets; before/after metrics are recorded in `benchmarks/results.md`. |
| **R5** | **Benchmark Orchestration & Committed Results Report:** Add `make bench` target in `Makefile` and commit `benchmarks/results.md` containing hardware/Docker environment, exact row counts, `EXPLAIN (ANALYZE, BUFFERS)` summary table (gated + informational), any tuning rationale, and `k6` percentile tables (`p50`, `p90`, `p95`, `p99`, RPS, error rate). | **Pass:** `make bench` documents/runs `cmd/bench` + `grafana/k6` cleanly; `benchmarks/results.md` contains real measured output from the current build turn (no fabricated/placeholder numbers). |
| **R6** | **Automated Tests & Full Gate:** Add `apps/api/cmd/bench/bench_test.go` covering: `APP_ENV=production` refusal on token export, plan-summary parser (seq scan detection + execution time extraction), and a small-scale `testcontainers-go` test verifying `tokens` + `explain` against a seeded DB. | **Pass:** `GOFLAGS='-p=2' make check` passes completely (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`). |

## Non-Goals
- Multilingual search precision/recall quality evaluation (**M2-3c**).
- Playwright E2E browser journeys (**M2-4**) or production deployment / final `README.md` (**M2-5**).
- Running 100k-row `k6` load tests inside GitHub Actions CI.
- Any `apps/web` UI changes, OpenAPI contract changes, or Parking Lot items (`docs/DEFERRED.md`).

## Ordered Implementation Plan
1. **Scaffold `apps/api/cmd/bench/`:**
   - `apps/api/cmd/bench/main.go` — CLI entrypoint (`explain`, `tokens` subcommands, flags `--db`, `--min-poems`, `--count`, `--out`, `--timeout`).
   - `apps/api/cmd/bench/tokens.go` — `APP_ENV=production` guard, balanced 5-language active user selection, HS256 JWT minting via `auth.SignAccessToken`, JSON file writer (mode `0600`).
   - `apps/api/cmd/bench/explain.go` — `ANALYZE` + parameterized `EXPLAIN (ANALYZE, BUFFERS, FORMAT TEXT)` runner for gated (`For You`, `SearchPoems`, `SearchUsers`) and informational (`Following`, `Explore`) queries, plan parser (`Seq Scan` / execution time / buffer stats), Markdown table output.
   - `apps/api/cmd/bench/bench_test.go` — Unit tests (`APP_ENV=production` block, parser edge cases) + small-scale `testcontainers-go` smoke test.
2. **Add `k6` scripts & fixtures:**
   - `benchmarks/k6/queries.json` — Deterministic 5-language search queries (`en`, `ur`, `tr` incl. `İ/ı`, `bn`, `ar` incl. diacritics; `poems` and `all` modes) matching `cmd/seed` corpus vocabulary.
   - `benchmarks/k6/for-you.js` — Warmup + sustained 20-VU authenticated `For You` scenario (page 1, cursor page 2, language filter) + bounded low-rate guest check (`<= 50 req/min`), enforcing `p(95) < 100ms` and `0` `429`/`5xx`.
   - `benchmarks/k6/search.js` — Warmup + sustained 20-VU authenticated multilingual `Search` scenario cycling `queries.json`, enforcing `p(95) < 150ms` and `0` `429`/`5xx`.
   - `.gitignore` — Add `benchmarks/k6/.tokens.json`.
3. **Wire `Makefile`:**
   - Add `bench` target in `Makefile` (`go run ./cmd/bench explain`, `go run ./cmd/bench tokens`, and `docker run --rm ... grafana/k6` for `for-you.js` and `search.js`).
4. **Run 100k-poem baseline & apply conditional tuning (if needed):**
   - Start Docker Compose (`make up`), seed `5,000` users / `100,000` poems (`go run ./cmd/seed --reset --users 5000 --poems 100000`), run `cmd/bench explain` and both `k6` scripts.
   - If baseline misses `< 100ms` / `< 150ms` `p95` or hits avoidable seq scans: add backward-compatible migration `apps/api/db/migrations/000003_discovery_benchmark_indexes.{up,down}.sql` and/or optimize `apps/api/db/queries/discovery.sql`, run `make gen`, sync `specs/data-model.md`, verify `go test -race ./internal/discovery`, and re-run the 100k benchmark.
5. **Commit measured results & update index:**
   - Write `benchmarks/results.md` with exact measured `EXPLAIN (ANALYZE, BUFFERS)` and `k6` outputs (including before/after if tuned).
   - Update `specs/codebase-map.md` (add `benchmarks/` row and `cmd/bench/main.go` under `apps/api/`).

## Verification Checklist
- **Targeted iteration checks:**
  - `cd apps/api && go test -race ./cmd/bench`
  - `cd apps/api && go test -race ./internal/discovery` *(if `discovery.sql` or migrations are touched)*
- **Scale runtime benchmark (Docker Compose, 100k poems):**
  - `make up` -> `cd apps/api && go run ./cmd/seed --reset --users 5000 --poems 100000` -> `make bench`
  - Confirm `For You` `p95 < 100ms`, `Search` `p95 < 150ms`, `0` `429`/`5xx`, and zero unexpected seq scans on gated `EXPLAIN (ANALYZE, BUFFERS)` plans.
  - Tear down or leave clean state (`docker compose down`) after capturing `benchmarks/results.md`.
- **Final gate:**
  - `GOFLAGS='-p=2' make check` (all Go + Web checks pass with zero warnings/skips).
- **Runtime / MCP smoke check:**
  - **Not warranted** — pure CLI, SQL, and `k6` benchmark slice with zero Web UI changes (`M2-3b` is eligible for `/spec-build --closeout`).
- **Manual checks:**
  - None required beyond reviewing measured metrics in `benchmarks/results.md`.
