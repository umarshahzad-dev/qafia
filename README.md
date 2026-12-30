# Qafia

**A multilingual, RTL-native literary social platform for writing, analyzing, and discovering poetry across English, Urdu, Turkish, Bengali, and Arabic.**

Built as a contract-first modular monolith in Go (`chi`, `huma/v2`, `pgx/v5`, `sqlc`, `asynq`) with a React 19 + TypeScript + Tailwind CSS v4 frontend, Qafia combines instant deterministic prosody analysis and diacritic-aware multilingual search with real-time SSE notifications, async Gemini literary analysis, and role-gated moderation.

---

## Features

- **Multilingual & RTL-First Editor:** Compose poetry in `en`, `ur`, `tr`, `bn`, and `ar` with automatic script detection, dedicated self-hosted literary fonts, draft/publish/archive lifecycle, and local unsaved-draft recovery.
- **Deterministic Prosody Engine (`< 5ms`):** Built-in pure Go analysis for rhyme schemes, meter, syllables, *radif*, *qafia*, *hece*, *matra*, and *rawi* across all 5 languages with zero external API calls.
- **Diacritic-Aware Search & Ranked Feeds:** Script-aware text normalization (`internal/textnorm`) paired with PostgreSQL `tsvector` + `pg_trgm` search, personalized For You / Following feeds, and 24-hour trending hashtags.
- **Social Graph & Safety:** Likes, nested comments, reposts, follows, curated collections (chapbooks), shareable Canvas PNG poem cards, bidirectional user blocking, and an auditable admin moderation queue.
- **Real-Time & Async AI:** Server-Sent Events (SSE) notifications with single-use tickets, plus optional asynchronous Google Gemini literary critique and draft assistance backed by Redis/asynq with retries and DLQ.
- **Security by Design:** In-memory short-lived JWTs, rotating `HttpOnly` refresh cookies with reuse detection, Argon2id password hashing, CSRF/CORS enforcement, and direct S3 presigned uploads with server-side magic-byte verification.

See [`docs/FEATURES.md`](docs/FEATURES.md) for the full feature breakdown.

---

## Tech Stack

| Layer | Technologies |
| --- | --- |
| **Backend** | Go 1.26, `chi/v5`, `huma/v2` (OpenAPI 3.1), `pgx/v5`, `sqlc`, `golang-migrate` |
| **Database & Cache** | PostgreSQL 16 (`pg_trgm`, FTS), Redis 7 (`go-redis/v9`, `hibiken/asynq`) |
| **Frontend** | React 19, Vite, TypeScript (`strict`), Tailwind CSS v4, React Router v7, TanStack Query |
| **Storage, Mail & AI** | S3-compatible (`aws-sdk-go-v2` / MinIO), SMTP / Resend, Google Gemini API |
| **Testing & Tooling** | `golangci-lint`, `govulncheck`, `testcontainers-go`, `k6`, Vitest, Playwright, Biome |

---

## Architecture

```mermaid
flowchart LR
    Web["React 19 SPA (Vite)"] -->|"JSON + Bearer JWT + HttpOnly Cookie"| API["Go API (chi + huma/v2)"]
    Web -->|"SSE Ticket Stream (/events/stream)"| API
    Web -->|"Presigned PUT (Direct Upload)"| S3["MinIO / S3"]
    API -->|"pgx/v5 + sqlc"| PG["PostgreSQL 16 + pg_trgm"]
    API -->|"Rate Limits, Cache, Pub/Sub, asynq"| Redis["Redis 7"]
    Worker["Go Worker (cmd/worker)"] -->|"asynq Queues & Cron"| Redis
    Worker --> PG
    Worker --> S3
    Worker -->|"SMTP / Resend"| Mail["Mailpit / Resend"]
    Worker -->|"Async Jobs (30s Timeout + DLQ)"| Gemini["Google Gemini API"]
```

- **Contract-First API:** Huma v2 exports [`apps/api/openapi.yaml`](apps/api/openapi.yaml), which generates typed TypeScript clients in [`packages/api-client`](packages/api-client) via `make gen`.
- **Pure Go Literary Packages:** [`apps/api/internal/textnorm`](apps/api/internal/textnorm) and [`apps/api/internal/prosody`](apps/api/internal/prosody) have zero database or network dependencies.

Further documentation: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) · [`docs/DATA_MODEL.md`](docs/DATA_MODEL.md) · [`docs/API_CONTRACT.md`](docs/API_CONTRACT.md) · [`docs/UI_UX.md`](docs/UI_UX.md) · [`docs/VISION.md`](docs/VISION.md)

---

## Project Structure

```text
qafia/
├── apps/
│   ├── api/                 # Go modular monolith (cmd/api, cmd/worker, cmd/seed, internal/*, db/)
│   └── web/                 # React 19 + Vite + TypeScript SPA
├── packages/
│   └── api-client/          # Generated TypeScript OpenAPI client (@qafia/api-client)
├── benchmarks/              # k6 load scripts, 100k-poem EXPLAIN results, search precision eval
├── docs/                    # Architecture, data model, API contract, features, UI/UX, vision
├── scripts/                 # Operational scripts (backup-restore drill)
├── docker-compose.yml       # Local stack (postgres, redis, minio, mailpit, api, worker, web)
└── Makefile                 # Dev, codegen, test, and benchmark commands
```

---

## Getting Started

### Prerequisites

- **Docker & Docker Compose** (for running the full stack locally)
- **Go 1.26+**, **Node.js 22+**, and **pnpm 10+** (only needed if running tests or codegen outside Docker)

### Installation

```sh
# 1. Clone the repository
git clone https://github.com/umarshahzad-dev/qafia.git
cd qafia

# 2. Create local environment file
cp .env.example .env

# 3. Start the full local stack (postgres, redis, minio, mailpit, api, worker, web)
make up
```

### Usage

Once running:
- **Web App:** `http://localhost:5173`
- **API & Health:** `http://localhost:8080/api/v1` (`http://localhost:8080/readyz`)
- **Mailpit (local email inbox):** `http://localhost:8025`
- **MinIO Console (local S3):** `http://localhost:9001`

Common development commands:

```sh
make check   # Run full Go + Web lint, typecheck, vulnerability scan, and tests
make gen     # Regenerate sqlc, openapi.yaml, and @qafia/api-client
make e2e     # Run Playwright end-to-end critical journeys
```

---

## Benchmarks

All numbers were measured directly against this repository (see [`benchmarks/results.md`](benchmarks/results.md) and [`benchmarks/search-eval.md`](benchmarks/search-eval.md)):

- **5-Language Prosody Corpus (`84` labeled poems):** `0.961` macro F1 in `0.30s` (`en` `0.985`, `ur` `0.987`, `tr` `0.919`, `bn` `0.913`, `ar` `1.000`).
- **Multilingual Search (`60` queries):** Normalized `internal/textnorm` lifted Macro F1 and MRR from `0.367` → **`1.000`** (`+0.633`).
- **`100,000`-Poem `k6` Load (`20` VUs, `60s`, `0.00%` errors):**
  - For You feed: `p50 = 15.00ms`, **`p95 = 33.60ms`** (SLA `< 100ms`)
  - Search: `p50 = 27.68ms`, **`p95 = 88.54ms`** (SLA `< 150ms`)
