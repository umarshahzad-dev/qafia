# Qafia — Software Architecture, Security & Operations

> Concrete technical blueprint. Every tool, boundary, env var, rate limit, and failure mode is locked. Zero TBDs.
> **Mandatory Linked Specs:** Before slicing or implementing any database or HTTP feature, always read `specs/data-model.md` and `specs/api-contract.md` alongside this file.

## 1. Architecture Style

- **Modular Monolith (Single Go Codebase + Worker Process):** One clean Go codebase (`apps/api`) organized into vertical domain modules with strict package boundaries. HTTP API (`cmd/api`) and `asynq` background worker (`cmd/worker`) compile from the same module and run side by side in Docker Compose.
- **Contract-First API:** Huma v2 generates `openapi.yaml` (OpenAPI 3.1) directly from Go request/response structs; `packages/api-client` generates typed TypeScript clients for `apps/web` via `openapi-typescript`. Zero manual schema duplication.
- **Custom Huma Error Envelope:** Override `huma.NewError` in `internal/platform/apperror.go` so all validation and domain errors serialize strictly to `specs/api-contract.md`'s `{ error: { code, message, fields?, requestId } }` envelope (do not use default RFC 9457 Problem Details).
- **No Premature Microservices:** All domain state lives in PostgreSQL 16; Redis 7 handles queues, rate limiting, trending cache, notification dedupe, and SSE Pub/Sub.

## 2. Locked Tech Stack

| Layer | Technology | Purpose |
| --- | --- | --- |
| Backend Language | Go 1.23+ | Low-memory (~20MB), compiled API + workers + prosody engine |
| HTTP & OpenAPI | `go-chi/chi/v5` + `danielgtaylor/huma/v2` | Routing, validation, automatic OpenAPI 3.1 generation |
| Database | PostgreSQL 16 + `pg_trgm` extension | Primary relational/transactional store & multilingual search |
| DB Access | `jackc/pgx/v5` + `sqlc` + `golang-migrate` | Compile-time type-safe SQL, zero ORM magic, versioned SQL migrations |
| Cache, Queue & Pub/Sub | Redis 7 + `redis/go-redis/v9` + `hibiken/asynq` | Async AI/email/cleanup jobs, DLQ, sliding-window rate limits, 24h trending cache, SSE fan-out |
| Auth & Crypto | `golang.org/x/crypto/argon2` (Argon2id) + `golang-jwt/jwt/v5` (HS256) + `google.golang.org/api/idtoken` | Password hashing, 15m JWTs, DB-backed rotating refresh cookies, Google OAuth |
| Media Storage | S3-compatible via `aws-sdk-go-v2` (MinIO locally -> Supabase Storage S3 / Cloudflare R2 in prod) | Direct presigned uploads, magic-byte validation, zero Base64 in DB |
| Transactional Email | Thin `EmailSender` interface (Mailpit SMTP locally -> Resend HTTP API in prod) | Email verification & password reset |
| AI Provider | Thin `AIProvider` interface -> Google Gemini REST/SDK (`GEMINI_MODEL` env, default `gemini-2.5-flash`) | Async literary analysis & draft generation |
| Frontend | React 19 + Vite + TypeScript (`strict: true`) + Tailwind CSS v4 + React Router v7 + TanStack Query | Responsive web SPA, shareable URLs, client-side poem cards |
| Logging & Observability | Go `log/slog` (JSON) + `X-Request-ID` + `/healthz` & `/readyz` + `/metrics` (Prometheus) | Structured request/worker logs and metrics |
| Testing & Quality | Go `testing` + `testcontainers-go` + `golangci-lint` + `govulncheck` + `k6`; Web: Vitest + Playwright + Biome + `pnpm audit` | Real Postgres/Redis integration tests, concurrency/IDOR tests, dep scanning, E2E |
| Local & Prod Deploy | Root `docker-compose.yml` + `Makefile` + GitHub Actions CI -> Free-tier split (Cloudflare Pages/Vercel + Render/Fly.io + Neon/Supabase + Redis Cloud 30MB + Supabase S3/R2 + Resend) | Zero-cost local dev and live demo |

## 3. Target Repository & Module Boundaries

```text
qafia/
├── AGENTS.md
├── Makefile                     # Single entry: make up, make gen, make check, make e2e, make promote-admin
├── docker-compose.yml           # postgres, redis, minio, mailpit, api, worker, web
├── .env.example                 # Authoritative env var template (zero real secrets)
├── specs/                       # Active agent source-of-truth specs
├── docs/DEFERRED.md             # Parking lot (strictly ignored by agents)
├── packages/api-client/         # Generated TS types & fetch client from openapi.yaml
└── apps/
    ├── api/
    │   ├── cmd/
    │   │   ├── api/main.go      # HTTP + SSE server (plus --export-openapi and --promote-admin flags)
    │   │   ├── worker/main.go   # asynq worker + periodic scheduler
    │   │   └── seed/main.go     # Synthetic 100k-poem benchmark seeder
    │   ├── db/
    │   │   ├── migrations/      # golang-migrate SQL files
    │   │   └── queries/         # sqlc SQL queries per domain
    │   └── internal/
    │       ├── platform/        # config, db, redis, s3, mail, slog, ratelimit, sse, apperror
    │       ├── auth/            # register, login, oauth, sessions, verify, reset, delete
    │       ├── users/           # profiles, language prefs, avatar/cover upload auth
    │       ├── poems/           # drafts, publish, edit, archive, hashtags, collections
    │       ├── prosody/         # deterministic rhyme/meter engine (en, ur, tr, bn; ar M2)
    │       ├── textnorm/        # 5-language Unicode/script normalizer & script detector
    │       ├── social/          # likes, comments, replies, follows, reposts, blocks, reports
    │       ├── discovery/       # ranked For You, Following, Explore, Trending, Search, Writers
    │       ├── notifications/   # DB records, prefs, 24h dedupe, Redis Pub/Sub -> SSE delivery
    │       ├── ai/              # async job submission, Gemini adapter, schema check, quotas
    │       └── admin/           # M2: report queue, hide content, suspend user, audit logs
    └── web/
        └── src/
            ├── app/             # router, providers (Auth, Query, Theme, SSE)
            ├── features/        # auth, feed, poem, editor, profile, search, notifications, settings, admin, legal
            └── shared/          # ui primitives, rtl/script helpers, poem-card canvas export
```

### Strict Module Rules

- HTTP handlers (`handler.go`) perform request binding and call `service.go`; handlers never run SQL directly.
- Cross-module reads use read-only repository/query interfaces or SQL views; mutations belong strictly to the owning module.
- `internal/prosody` and `internal/textnorm` are **pure Go packages with zero DB/network imports** so they run in `< 5ms` synchronously and unit-test deterministically.

## 4. Core Subsystems Design

### 4.1 Multilingual Text Normalization (`internal/textnorm`)

Applied identically at write time (populating `search_text` and `normalized_tags`) and query time:

1. **Unicode NFC** normalization + whitespace collapse (original `content` is never altered—only indexed derivatives).
2. **Turkish (`tr`):** Locale-aware lowercase (`İ -> i`, `I -> ı`) plus ASCII-folded search companion tokens (`ı/i`, `ğ/g`, `ş/s`, `ç/c`, `ö/o`, `ü/u`) for typo tolerance.
3. **Arabic & Urdu (`ar`, `ur`):** Strip diacritics/harakat (`\u064B-\u065F`, `\u0670`, tatweel `\u0640`); unify Alef forms (`أ إ آ -> ا`), Yeh forms (`ي ى ی ے -> ي` in search index while keeping distinct `ے/ی` for Urdu prosody), Kaf (`ك -> ک`), Heh/Teh Marbuta (`ة ه -> ه`).
4. **Bengali (`bn`):** NFC normalization, zero-width joiner/non-joiner cleanup, and Nukta canonicalization (`য়/য`, `ড়/র` search folding).
5. **Script Detector:** Deterministic Unicode block frequency heuristic to suggest primary language in the editor (`en`, `ur`, `bn`, `tr`, `ar`).

### 4.2 Deterministic Prosody Engine (`internal/prosody`)

- Executes synchronously on poem publish/edit (`< 5ms`) and stores structured JSONB result on `poems.prosody_result`.
- **English (`en`):** Stanza segmentation, normalized phonetic suffix rhyme grouping (`AABB`, `ABAB`, `free`), vowel-cluster syllable count per line.
- **Urdu (`ur`):** Detects repeating end-phrase **Radif** across rhyming couplets/lines, isolates preceding **Qafia** rhyme stem with Perso-Arabic vowel/consonant matching, identifies Ghazal *matla* (opening couplet) structure.
- **Turkish (`tr`):** Exact Turkish vowel-count **Hece** meter (`7`, `8`, `11`, `14` syllable patterns + *durak* caesura hint) + end-rhyme **Redif / Uyak** split with Turkish `İ/ı` rules.
- **Bengali (`bn`):** Line/stanza rhyme-scheme detection and Bengali syllable/*matra* rhythm pattern classification.
- **Arabic (`ar`):** Classical *qafiya* end-rhyme consonant (*rawi*) and *qafiya* scheme extraction (`qafiya_rawi`), handling *wasl* vowels/pronominal suffixes and feminine `-ة`.
- Verified in CI against a version-controlled hand-labeled corpus (`internal/prosody/testdata/`, `>= 60` poems) reporting precision, recall, and F1.

### 4.3 Ranked Feed, Trending, Writers & Search (`internal/discovery`)

- **For You Feed:** Deterministic SQL ranking over published, non-hidden, non-blocked poems (30-day hot window with automatic fallback to older poems when fewer than `limit` rows exist):

```text
score = (langWeight * followBoost * (1 + 2*likes + 3*comments + 4*reposts)) / ((ageHours + 2) ^ 1.5)

langWeight  = 2.0 (primaryLanguage) | 1.3 (other selectedLanguages) | 0.4 (fallback)
followBoost = 1.5 (if following author) | 1.0 (otherwise)
```

- **Stable Keyset Pagination:** Cursors encode `base64url(anchor_ts, phase, last_score, last_published_at, last_id)`. Computing `ageHours` relative to `anchor_ts` guarantees stable ranking without duplicates or skips between pages.
- **Trending (24h Cached):** `asynq` periodic job runs every 15 minutes per language (`en`, `ur`, `bn`, `tr`, `ar`), computes top 10 hashtags and top 20 poems from the past 24 hours, and caches JSON in Redis (`trending:tags:{lang}`, `trending:poems:{lang}`, TTL 30m).
- **Writer Discovery (`GET /discover/writers`):** Recommends active and emerging poets sharing the viewer's `primaryLanguage` / `selectedLanguages` (prioritizing recent publishing activity alongside follower diversity, excluding self, already-followed, suspended, and blocked users).
- **Search:** Queries PostgreSQL `search_vector` (`tsvector` GIN) + `pg_trgm` trigram similarity on `search_text` and `users.username` / `display_name`, excluding blocked users.

### 4.4 Async AI Pipeline (`internal/ai`)

1. Client calls `POST /api/v1/poems/{id}/ai-analysis` or `POST /api/v1/ai/generate`.
2. **Cached Analysis Short-Circuit:** For `ai-analysis`, if a non-stale `poem_ai_analyses` row (`is_stale = FALSE`) already exists for the poem, return `200 OK` immediately with the cached analysis (consumes zero daily quota and zero Gemini tokens).
3. Otherwise, API verifies email-verified status + Redis daily quota (`ai:quota:analysis:{userId}:{YYYY-MM-DD} <= 10`; `ai:quota:generate:{userId}:{YYYY-MM-DD} <= 5`) + single active-job lock per user.
4. API creates `ai_jobs` row (`status = queued`), enqueues `asynq` task, and returns `202 Accepted` with `jobId`.
5. Worker calls Gemini with **30s timeout**, validates strict JSON output against Go structs, persists result (`status = completed`), and publishes `ai_job_completed` to Redis Pub/Sub -> SSE.
6. Failures retry up to **3 times** with exponential backoff (`5s, 20s, 60s`) before moving to the `asynq` Dead-Letter Queue (`status = failed`, safe user error message).

### 4.5 Media Upload Pipeline (`internal/users`)

1. Client requests presigned `PUT` URL (`POST /api/v1/media/presign`) with `purpose` (`avatar | cover`), `contentType`, and `sizeBytes`.
2. Server validates allowlisted MIME (`image/jpeg`, `image/png`, `image/webp`) and size (Avatar `<= 2MB`, Cover `<= 5MB`), creates `media_assets` row (`status = pending`), and returns a 5-minute presigned S3 URL + `mediaId`.
3. Client uploads directly to MinIO/S3, then calls `POST /api/v1/media/{mediaId}/confirm`.
4. Server reads the first 512 bytes from S3 (`GetObject` range `bytes=0-511`), verifies real **magic bytes** via `http.DetectContentType` / WebP header check, marks `status = active`, and attaches the URL to the user profile. Invalid files are immediately deleted from S3.
5. Daily `asynq` cleanup job purges `pending` assets older than 1 hour and orphaned S3 keys.

### 4.6 Realtime Notifications (`internal/notifications`)

- Authenticated clients obtain a single-use 30-second SSE ticket (`POST /api/v1/events/ticket`) and subscribe to `GET /api/v1/events/stream?ticket=...` so JWTs never appear in URL query logs.
- **24-Hour Anti-Spam Deduplication:** Before inserting a social notification (`poem_liked`, `comment_liked`, `poem_reposted`, `user_followed`), check Redis key `notif:dedupe:{recipientId}:{actorId}:{type}:{targetId}` (TTL 24h) via `SET NX`. Repeated toggle spam produces at most one notification per 24h window.
- Inserted notifications publish to Redis channel `events:user:{userId}`. API instances fan out to open SSE connections with 25-second heartbeat comments (`: ping`).
- Daily `asynq` cleanup job deletes notifications older than 90 days.

## 5. Concrete Security Rules & Environment Contract

- **Authentication:** Access JWT (`15m`, HS256, `sub`, `role`, `ver` claims) stored in JS memory only (never `localStorage`). Refresh token (`7d`, 32-byte cryptographically random, SHA-256 hashed in `refresh_tokens` table) sent only via `HttpOnly; Secure; SameSite=Lax; Path=/api/v1/auth` cookie (`COOKIE_SECURE=false` allowed strictly when `APP_ENV=development` on `localhost`).
- **Refresh Rotation & Reuse Detection:** Every `/auth/refresh` rotates the token inside its `family_id`. Presenting an already-used token immediately revokes the entire `family_id` and returns `401 TOKEN_REUSE_DETECTED`.
- **CSRF Protection:** State-changing cookie endpoints (`/auth/refresh`, `/auth/logout`) require custom header `X-Requested-With: QafiaWeb` and strict `Origin` allowlist verification.
- **Object-Level Authorization (IDOR):** Every read/write enforces ownership, visibility (`DRAFT`/`ARCHIVED` visible only to author), and bidirectional `blocks`. Client-supplied `authorId`, `role`, or counter fields are never bound.
- **Admin Bootstrap:** `POST /auth/register` always creates `role = 'user'`. Promoting an admin happens strictly out-of-band via CLI (`make promote-admin EMAIL=admin@example.com` -> `go run ./cmd/api --promote-admin <email>`).
- **Anti-Enumeration:** `/auth/login` -> generic `401 INVALID_CREDENTIALS`; `/auth/forgot-password` -> always `200 OK`; `/auth/register` -> specific `409 USERNAME_TAKEN` for public username, generic `409 REGISTRATION_CONFLICT` for email.
- **Headers & CORS:** Strict CORS origin allowlist (`ALLOWED_ORIGINS` env); `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, JSON request body cap `1 MB`.
- **Secrets & Logging:** Never log passwords, tokens, cookies, reset links, or API keys. Zero secrets committed to Git.

### Rate Limits (Redis Sliding Window)

| Endpoint Group | Limit | Key |
| --- | --- | --- |
| Auth (`/login`, `/register`, `/forgot-password`, `/reset-password`) | 10 req / 15 min | Client IP |
| Poem Publish | 10 req / 1 hr | User ID |
| Social Writes (like, comment, follow, repost, report) | 60 req / 1 min | User ID |
| Feed, Explore, Writers & Search Reads | 60 req / 1 min | User ID or IP |
| AI Literary Analysis | 10 jobs / day (1 concurrent; cached hits free) | User ID |
| AI Draft Generation | 5 jobs / day (1 concurrent) | User ID |

### Authoritative Environment Variables (`.env.example`)

| Variable | Scope | Example / Rule |
| --- | --- | --- |
| `APP_ENV` | API / Worker | `development` \| `staging` \| `production` |
| `API_PORT` | API | `8080` |
| `APP_BASE_URL` | API / Worker | `http://localhost:5173` (used in verification/reset email links) |
| `ALLOWED_ORIGINS` | API | Comma-separated CORS allowlist (`http://localhost:5173`) |
| `COOKIE_SECURE` | API | `false` in local HTTP dev; mandatory `true` in staging/prod |
| `COOKIE_SAMESITE` | API | `lax` (default) or `none` (cross-site free-tier prod; requires `COOKIE_SECURE=true`) |
| `EMBED_WORKER` | API | `false` (default); opt-in `true` for single-container free-tier PaaS deploys |
| `DATABASE_URL` | API / Worker | `postgres://qafia:qafia@postgres:5432/qafia?sslmode=disable` |
| `REDIS_URL` | API / Worker | `redis://redis:6379/0` |
| `JWT_ACCESS_SECRET` | API | Min 32-byte random secret (fail-fast on startup if shorter) |
| `GOOGLE_CLIENT_ID` | API / Web | OAuth 2.0 Web Client ID (also exposed to web as `VITE_GOOGLE_CLIENT_ID`) |
| `S3_ENDPOINT` | API / Worker | `http://minio:9000` (MinIO locally; R2/Supabase endpoint in prod) |
| `S3_PRESIGN_ENDPOINT` | API | Optional browser-reachable endpoint for presigned PUT URLs (`http://localhost:9000` locally) |
| `S3_REGION` | API / Worker | `us-east-1` or `auto` |
| `S3_BUCKET` | API / Worker | `qafia-media` |
| `S3_ACCESS_KEY` | API / Worker | S3 access key |
| `S3_SECRET_KEY` | API / Worker | S3 secret key |
| `S3_PUBLIC_BASE_URL` | API | Public bucket/CDN URL returned for confirmed avatars/covers |
| `MAIL_PROVIDER` | Worker | `smtp` (Mailpit locally) \| `resend` (prod) |
| `SMTP_ADDR` | Worker | `mailpit:1025` (used when `MAIL_PROVIDER=smtp`) |
| `RESEND_API_KEY` | Worker | Used when `MAIL_PROVIDER=resend` |
| `MAIL_FROM` | Worker | `Qafia <no-reply@qafia.local>` |
| `GEMINI_API_KEY` | Worker | Server-side only; never exposed to `apps/web` |
| `GEMINI_MODEL` | Worker | `gemini-2.5-flash` |
| `VITE_API_BASE_URL` | Web | `http://localhost:8080/api/v1` |

## 6. Verification Commands, CI Gates, Backups & Rollback

### Standard Commands (`Makefile`)

- `make up` — Start full local stack via Docker Compose (`postgres`, `redis`, `minio`, `mailpit`, `api`, `worker`, `web`).
- `make gen` — Run `sqlc generate`, export `openapi.yaml` via `cmd/api --export-openapi`, and run `openapi-typescript` into `packages/api-client`.
- `make check` — Single combined verification gate: `golangci-lint run`, `govulncheck ./...`, `go test -race ./...` (incl. `testcontainers-go`), `pnpm --filter web biome check`, `pnpm --filter web typecheck`, `pnpm --filter web test`, `pnpm audit --audit-level=high`.
- `make e2e` — Run Playwright critical user journeys against the local stack.
- `make backup-drill` — Run `scripts/backup-restore-drill.sh` (`pg_dump -Fc` -> ephemeral `postgres:16-alpine` `pg_restore` + parity verification).
- `make promote-admin EMAIL=<email>` — Promote an existing verified user to `role = admin`.

### Backup, Restore & Rollback Operations

- **Backups:** Production PostgreSQL uses managed daily automated snapshots / Point-in-Time Recovery (Neon/Supabase) plus weekly encrypted `pg_dump` export. Restore procedure is verified into a scratch Docker Postgres instance before any major release.
- **Migrations & Rollback:** Migrations are strictly backward-compatible (expand-and-contract) so rolling back an application container image to the previous immutable Git-SHA tag works without destructive down-migrations. Schema regressions are resolved via forward-fix migrations.

### Canonical Go Handler/Service Style

```go
func (s *Service) PublishPoem(ctx context.Context, actorID, poemID uuid.UUID) (PoemDTO, error) {
	poem, err := s.repo.GetByID(ctx, poemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemDTO{}, apperror.NotFound("NOT_FOUND", "Poem not found.")
	}
	if err != nil {
		return PoemDTO{}, fmt.Errorf("get poem %s: %w", poemID, err)
	}
	if poem.AuthorID != actorID {
		return PoemDTO{}, apperror.Forbidden("FORBIDDEN", "You do not own this poem.")
	}
	prosodyRes := s.prosody.Analyze(poem.Language, poem.Content)
	return s.repo.MarkPublished(ctx, poemID, prosodyRes)
}
```

## 7. Architecture Decision Records (ADRs)

| ID | Decision | Why | Rejected Alternative |
| --- | --- | --- | --- |
| ADR-001 | Go (`chi` + `huma`) + `pgx`/`sqlc` over Node/Express + Mongoose | ~20MB RAM on free-tier hosting, compile-time SQL safety, native concurrency for SSE/workers/prosody, stronger backend CV differentiation. | TypeScript/Fastify + Drizzle (faster shared types, weaker systems CV signal); MongoDB (poor relational graph & multilingual FTS). |
| ADR-002 | Language as discovery preference, not hard profile wall | Preserves shareable poem links, SEO, and guest browsing while avoiding cache-key explosion and bypassable security theater. | Strict cross-language profile blocking (trivially bypassed via English selection; broke guest URLs). |
| ADR-003 | PostgreSQL FTS + `pg_trgm` + custom normalizer over dedicated search cluster | Zero extra production containers/cost, works natively in `testcontainers-go` CI, supports custom 5-language normalization benchmarks. | Typesense / Meilisearch / Elasticsearch (extra hosted infra cost for MVP; still swappable behind `discovery` later). |
| ADR-004 | Redis 7 + `asynq` + SSE (with single-use ticket) over WebSockets / 15s polling | Eliminates polling load, provides real DLQ/retries/rate-limiting/trending cache/dedupe, runs free in Docker and Redis Cloud 30MB demo tier. | 15s HTTP polling (self-DDoS); WebSockets (unnecessary bidirectional overhead when live Majlis is deferred). |
| ADR-005 | Direct S3 presigned uploads + server magic-byte verification over Base64 in DB | Eliminates DB bloat and RAM cache thrashing, standard cloud pattern (MinIO locally -> Supabase S3/R2 in prod). | Base64 Data URIs in DB (existing debt); Cloudinary (vendor lock-in). |