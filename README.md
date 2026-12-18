# Qafia

**Qafia** is a multilingual, RTL-native literary social platform for publishing, analyzing, and discovering poetry across **English (`en`)**, **Urdu (`ur`)**, **Turkish (`tr`)**, **Bengali (`bn`)**, and **Arabic (`ar`)**.

Built as a contract-first modular monolith in Go (`chi`, `huma/v2`, `pgx/v5`, `sqlc`, `asynq`) with a React 19 + TypeScript + Tailwind CSS v4 frontend, Qafia combines deterministic `< 5ms` prosody analysis and script-aware PostgreSQL full-text search with real-time SSE notifications, async Gemini literary analysis, and role-gated moderation.

---

## Architecture

```mermaid
flowchart LR
    Web["React 19 SPA (Cloudflare Pages / Vite)"] -->|"HTTPS JSON + Bearer JWT + HttpOnly Refresh Cookie"| API["Go API (chi + huma/v2)"]
    Web -->|"SSE Ticket Stream (/events/stream)"| API
    Web -->|"Presigned PUT (Direct Upload)"| S3["MinIO / Cloudflare R2 / Supabase S3"]
    API -->|"pgx/v5 + sqlc"| PG["PostgreSQL 16 + pg_trgm"]
    API -->|"Rate Limits, Cache, Pub/Sub, asynq"| Redis["Redis 7"]
    Worker["Go Worker (cmd/worker or EMBED_WORKER=true)"] -->|"asynq Queues & Cron"| Redis
    Worker --> PG
    Worker --> S3
    Worker -->|"SMTP / Resend"| Mail["Mailpit / Resend"]
    Worker -->|"Async Jobs (30s Timeout + DLQ)"| Gemini["Google Gemini API"]
```

- **Contract-First OpenAPI 3.1:** Huma v2 exports [`apps/api/openapi.yaml`](apps/api/openapi.yaml), which generates typed TypeScript clients in [`packages/api-client`](packages/api-client) via `make gen`.
- **Pure Go Literary Engines:** [`apps/api/internal/textnorm`](apps/api/internal/textnorm) and [`apps/api/internal/prosody`](apps/api/internal/prosody) have zero database or network imports.
- **Worker Deployment Modes:** `cmd/worker` runs as a dedicated container by default (`EMBED_WORKER=false` in Docker Compose and multi-replica production). Single-container \$0 free-tier PaaS deploys can set `EMBED_WORKER=true` (see [`render.yaml`](render.yaml)) to run the shared `internal/workerapp` runner inside `cmd/api`.

---

## Tech Stack

| Layer | Choice | Details |
| --- | --- | --- |
| **Backend** | Go 1.26, `chi/v5`, `huma/v2` | Modular monolith (`auth`, `users`, `poems`, `social`, `discovery`, `notifications`, `ai`, `admin`, `prosody`, `textnorm`) |
| **Database** | PostgreSQL 16, `pgx/v5`, `sqlc`, `golang-migrate` | `pg_trgm` + `tsvector` FTS, partial covering indexes, atomic social counter transactions |
| **Queue & Cache** | Redis 7, `go-redis/v9`, `hibiken/asynq` | Sliding-window rate limits, 24h trending cache, notification dedupe, SSE Pub/Sub, 3-retry AI DLQ |
| **Frontend** | React 19, Vite, TypeScript (`strict`), Tailwind v4 | React Router v7, TanStack Query, `@fontsource` self-hosted fonts per script, Canvas PNG share cards |
| **Storage & Mail** | `aws-sdk-go-v2` (MinIO / R2 / Supabase S3), Mailpit / Resend | Direct presigned PUT uploads + server 512-byte magic-byte verification |
| **Quality & E2E** | `golangci-lint`, `govulncheck`, `testcontainers-go`, `k6`, Vitest, Playwright, Biome | Zero-mock Postgres/Redis integration tests, concurrency/IDOR tests, full E2E critical journeys |

---

## Quickstart & Operational Commands

```sh
# 1. Start full local stack (postgres, redis, minio, mailpit, api, worker, web)
make up

# 2. Regenerate sqlc, openapi.yaml, and @qafia/api-client after schema/endpoint edits
make gen

# 3. Run full backend + frontend verification gate
make check

# 4. Run Playwright end-to-end critical journeys against Docker Compose
make e2e

# 5. Run EXPLAIN (ANALYZE, BUFFERS) + k6 100k-poem load benchmarks
make bench

# 6. Run live pg_dump / pg_restore verification drill into scratch postgres:16-alpine
make backup-drill

# 7. Promote an existing verified account to role=admin out-of-band
make promote-admin EMAIL=admin@example.com
```

> **Windows Note:** Run `GOFLAGS='-p=2' make check` if parallel `testcontainers-go` test binaries hit Windows virtual memory limits under `-race`.

---

## Security Highlights

- **Token & Session Hygiene:** 15-minute HS256 access JWTs stay in React memory only (never `localStorage`/`sessionStorage`). Rotating 7-day refresh tokens use `HttpOnly` cookies (`SameSite=Lax` locally, configurable `SameSite=None; Secure` for cross-site free-tier deploys) with SHA-256 DB storage and `family_id` reuse detection (`401 TOKEN_REUSE_DETECTED`).
- **CSRF & CORS:** Cookie-backed endpoints require `X-Requested-With: QafiaWeb` plus strict `ALLOWED_ORIGINS` allowlist verification.
- **Passwords & Media:** Argon2id password hashing; direct S3 presigned PUT uploads verified via server-side 512-byte magic-byte inspection (`image/jpeg`, `image/png`, `image/webp`) with invalid uploads deleted immediately.
- **Authorization & Safety:** Server-enforced ownership, `email_verified`, `role`, `403 ACCOUNT_SUSPENDED`, bidirectional `blocks` visibility filtering, immutable `admin_audit_logs`, and non-root Alpine containers (`USER qafia`).

---

## Measured Benchmarks & Verification

All numbers below were directly measured against this repository.

### 1. 5-Language Deterministic Prosody Corpus (`84` Labeled Poems)

Measured via `cd apps/api && go test -v -run TestProsodyCorpusEvaluation ./internal/prosody` (`0.30s` total evaluation):

| Language | Poems | Precision | Recall | F1 | Feature Accuracy |
| --- | ---: | ---: | ---: | ---: | ---: |
| English (`en`) | 16 | 1.000 | 0.970 | 0.985 | 56 / 59 (0.949) |
| Urdu (`ur`) | 16 | 0.974 | 1.000 | 0.987 | 71 / 74 (0.959) |
| Turkish (`tr`) | 16 | 0.971 | 0.872 | 0.919 | 72 / 76 (0.947) |
| Bengali (`bn`) | 16 | 1.000 | 0.840 | 0.913 | 63 / 69 (0.913) |
| Arabic (`ar`) | 20 | 1.000 | 1.000 | 1.000 | 100 / 100 (1.000) |
| **Macro Total** | **84** | — | — | **0.961** | — |

### 2. Multilingual Search Precision / Recall Lift (`60` Queries)

Measured via PostgreSQL 16 `testcontainers-go` (`benchmarks/search-eval.md`):

| Metric | Unnormalized Baseline | Normalized (`internal/textnorm`) | Absolute Lift |
| --- | ---: | ---: | ---: |
| Macro Precision | 0.367 | **1.000** | +0.633 |
| Macro Recall | 0.367 | **1.000** | +0.633 |
| Macro F1 | 0.367 | **1.000** | +0.633 |
| Mean Reciprocal Rank (MRR) | 0.367 | **1.000** | +0.633 |

### 3. `100,000`-Poem Scale `k6` & `EXPLAIN (ANALYZE, BUFFERS)` Results

Measured against `cmd/seed --users 5000 --poems 100000` (`benchmarks/results.md`):

- **`k6` Load (`20` VUs, `60s` sustained + warmup, `0.00%` errors, `0` `429`/`5xx`):**
  - `for-you.js` (`4,423` requests, `61.55` RPS): `p50 = 15.00ms`, **`p95 = 33.60ms`** (SLA `< 100ms`), `p99 = 71.39ms`
  - `search.js` (`4,104` requests, `57.53` RPS): `p50 = 27.68ms`, **`p95 = 88.54ms`** (SLA `< 150ms`), `p99 = 148.74ms`
- **Key `EXPLAIN (ANALYZE, BUFFERS)` Speedups (Baseline -> Tuned):**
  - `For You (hot page 1)`: `1290.02ms` -> **`3.50ms`** (`368.6x`, Index Only Scan)
  - `For You (hot page 2 cursor)`: `2366.13ms` -> **`4.89ms`** (`483.9x`, Index Only Scan)
  - `SearchPoems (bn)`: `2782.06ms` -> **`5.69ms`** (`488.9x`)
  - `SearchPoems (ar diacritics)`: `1444.21ms` -> **`7.61ms`** (`189.8x`)
  - `SearchPoems (tr İ/ı)`: `2525.36ms` -> **`49.17ms`** (`51.4x`)

### 4. Verified `pg_dump` / `pg_restore` Drill (`make backup-drill`)

Executed against the live Docker Compose PostgreSQL 16 database (`100,009` poems, `5,020` users):

- **Dump (`pg_dump --format=custom`):** `63,580,822` bytes in `11s`
- **Restore (`pg_restore --exit-on-error` into ephemeral `postgres:16-alpine`):** `54s`
- **Verified Invariants:** `pg_trgm=1`, `schema_migrations=3:false`, `13 / 13` core tables exact row-count parity, and live `search_vector @@ plainto_tsquery('simple', 'love')` query parity.

---

## Deployment

See [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) for the complete free-tier deployment guide (Cloudflare Pages + Render Blueprint [`render.yaml`](render.yaml) + Neon/Supabase + Redis Cloud + Cloudflare R2/Supabase S3 + Resend), out-of-band admin promotion, and Git-SHA rollback procedures.
