# Qafia — Free-Tier Deployment & Operations Runbook

## 1. Free-Tier Production Topology

Qafia splits static SPA delivery from the Go API + background worker so the entire stack can run on zero-cost managed tiers:

| Layer | Service | Role & Free-Tier Notes |
| --- | --- | --- |
| **Web SPA** | **Cloudflare Pages** (or Vercel) | Hosts `apps/web/dist` with [`apps/web/public/_redirects`](../apps/web/public/_redirects) (SPA fallback) and [`apps/web/public/_headers`](../apps/web/public/_headers) (security + immutable asset cache headers). |
| **Go API (+ Opt-In Worker)** | **Render** (`render.yaml` Docker Web Service) | Runs [`apps/api/Dockerfile`](../apps/api/Dockerfile) (`api` final stage, non-root `qafia` user). Uses `PORT` fallback and opt-in `EMBED_WORKER=true` so HTTP + `asynq` server/cron run in one \$0 container. |
| **PostgreSQL 16** | **Neon** or **Supabase Postgres** | Primary relational + `pg_trgm` / FTS store. Migrations run idempotently at API boot via `apidb.MigrateUp`. Append `?pool_max_conns=10` to `DATABASE_URL` if your free-tier connection cap is tight. |
| **Redis 7** | **Redis Cloud** (30 MB free plan) | Rate limits, `asynq` queues/scheduler, 24h trending cache, notification dedupe, and SSE Pub/Sub. Supports TLS `rediss://` URLs natively in both `go-redis` and `asynq`. |
| **Object Storage (S3)** | **Cloudflare R2** or **Supabase Storage (S3)** | Presigned direct avatar/cover uploads + server 512-byte magic-byte verification. |
| **Transactional Email** | **Resend** | `MAIL_PROVIDER=resend` for email verification and password reset emails. |
| **AI & OAuth** | **Google Gemini API** + **Google Identity Services** | Server-side Gemini (`GEMINI_API_KEY` never exposed to `apps/web`) and optional Google One-Tap / Sign-In (`GOOGLE_CLIENT_ID`). |

---

## 2. `EMBED_WORKER=true` vs. Dedicated Worker

- **Default (`EMBED_WORKER=false`):** Used in local `docker-compose.yml` and multi-replica production deployments where `cmd/worker` runs as its own container/service (`docker build --target worker -f apps/api/Dockerfile apps/api`).
- **Single-Container Free Tier (`EMBED_WORKER=true`):** Strictly opt-in for single-instance \$0 hosting (configured in [`render.yaml`](../render.yaml)). `cmd/api` shares `internal/workerapp` with `cmd/worker` to run the `asynq` server, 3 cron schedules, and trending warmup inside the API process and shuts them down alongside the HTTP server on `SIGINT`/`SIGTERM`.
- **Scaling Rule:** When scaling `api` beyond 1 replica or upgrading to a paid background worker tier, set `EMBED_WORKER=false` on the web service and deploy the dedicated `worker` target separately to avoid duplicate worker concurrency on a single Redis instance.

---

## 3. Step-by-Step Provisioning & Environment Wiring

### A. PostgreSQL 16 (Neon or Supabase)

1. Create a PostgreSQL 16 database and copy the pooled/direct connection string (`sslmode=require`).
2. Note on `pg_trgm`: Qafia's initial migration (`000001_initial_schema.up.sql`) executes `CREATE EXTENSION IF NOT EXISTS pg_trgm;` automatically on first API startup.
3. Optional free-tier pool cap: Qafia's `platform.BuildDBPoolConfig` defaults `MaxConns` to `25` for 100k-scale concurrency, and honors an explicit `pool_max_conns` query parameter when set (for example, `postgres://.../qafia?sslmode=require&pool_max_conns=10`).

### B. Redis Cloud (30 MB Free Tier)

1. Provision a Redis 7 database on Redis Cloud and enable TLS if required by your endpoint.
2. Copy the connection URL (`rediss://default:<password>@<host>:<port>`). Both `go-redis/v9` and `hibiken/asynq` accept `rediss://` directly via `REDIS_URL`.

### C. Object Storage (Cloudflare R2 or Supabase Storage S3)

1. Create a bucket (e.g., `qafia-media`) and enable public read access via a custom domain or R2 `r2.dev` public URL for `S3_PUBLIC_BASE_URL`.
2. Add a bucket **CORS policy** allowing `PUT` and `HEAD` from your Cloudflare Pages origin (`https://<your-site>.pages.dev`) with `Content-Type` header allowed so browser presigned uploads succeed.
3. Generate S3-compatible access keys (`S3_ACCESS_KEY`, `S3_SECRET_KEY`) and set:
   - `S3_ENDPOINT`: `https://<account-id>.r2.cloudflarestorage.com` (or Supabase S3 endpoint)
   - `S3_REGION`: `auto` (R2) or your Supabase region
   - `S3_BUCKET`: `qafia-media`
   - `S3_PUBLIC_BASE_URL`: `https://<public-bucket-host>` (no trailing slash; omit `S3_PRESIGN_ENDPOINT` in production unless your presign host differs from `S3_ENDPOINT`).

### D. Transactional Email (Resend) & Google OAuth

1. In Resend, verify your sending domain (or use Resend's onboarding sender for personal testing), create an API key, and set `MAIL_PROVIDER=resend`, `RESEND_API_KEY`, and `MAIL_FROM="Qafia <no-reply@yourdomain.com>"`.
2. *(Optional)* In Google Cloud Console, create an OAuth 2.0 Web Client ID, add your Cloudflare Pages origin under **Authorized JavaScript origins**, and set `GOOGLE_CLIENT_ID` (API) and `VITE_GOOGLE_CLIENT_ID` (Web).

### E. Render Blueprint (`render.yaml`)

1. Connect the repository in Render via **New -> Blueprint** and select [`render.yaml`](../render.yaml).
2. Render injects `PORT` automatically (`platform.LoadConfig` falls back from `API_PORT` to `PORT`).
3. Fill every `sync: false` environment variable in the Render dashboard:
   - `APP_BASE_URL`: `https://<your-site>.pages.dev` (used in verification/reset links)
   - `ALLOWED_ORIGINS`: `https://<your-site>.pages.dev` (comma-separated if you also attach a custom domain)
   - `JWT_ACCESS_SECRET`: 32+ byte cryptographically random secret (`openssl rand -hex 32`)
   - `DATABASE_URL`, `REDIS_URL`, `S3_*`, `RESEND_API_KEY`, `MAIL_FROM`, `GEMINI_API_KEY`, `GOOGLE_CLIENT_ID`
4. Keep `COOKIE_SECURE=true` and `COOKIE_SAMESITE=none` so cross-site `*.pages.dev` -> `*.onrender.com` refresh cookies work alongside `X-Requested-With: QafiaWeb` and strict `Origin` CSRF validation.

### F. Cloudflare Pages (`apps/web`)

1. Connect the repository in **Cloudflare Pages -> Create a project**.
2. Configure build settings:
   - **Root directory:** `/` (repository root, required for pnpm workspace `@qafia/api-client`)
   - **Build command:** `pnpm install --frozen-lockfile && pnpm --filter web build`
   - **Build output directory:** `apps/web/dist`
   - **Environment variables:** `NODE_VERSION=22`, `VITE_API_BASE_URL=https://<your-render-service>.onrender.com/api/v1`, `VITE_GOOGLE_CLIENT_ID=<your-google-client-id>`
3. Vite copies [`apps/web/public/_redirects`](../apps/web/public/_redirects) and [`apps/web/public/_headers`](../apps/web/public/_headers) into `apps/web/dist/` automatically.

---

## 4. Out-of-Band Admin Bootstrap

Registration (`POST /api/v1/auth/register`) always assigns `role = 'user'`. To promote a verified account to `admin` against any target database:

```sh
DATABASE_URL="postgres://..." make promote-admin EMAIL="admin@example.com"
```

---

## 5. Verified `pg_dump` / `pg_restore` Backup Drill

Qafia provides a Docker-native backup and restore verification script at [`scripts/backup-restore-drill.sh`](../scripts/backup-restore-drill.sh) (`make backup-drill`).

### Recorded Drill Output (2026-12-18)

Executed via `make backup-drill` against the running Docker Compose `postgres:16-alpine` instance populated with the 100k-poem benchmark + E2E dataset:

- **Dump (`pg_dump --format=custom`):** `63,580,822` bytes in `11s`
- **Scratch Restore (`postgres:16-alpine`, `pg_restore --no-owner --no-privileges --exit-on-error`):** `54s`
- **Extensions & Schema State:** `pg_trgm=1`, `schema_migrations=3:false`
- **Row-Count Parity (Source vs. Restored Scratch):**

| Table | Source Rows | Restored Rows | Status |
| --- | ---: | ---: | --- |
| `languages` | 5 | 5 | OK |
| `users` | 5,020 | 5,020 | OK |
| `poems` | 100,009 | 100,009 | OK |
| `hashtags` | 198 | 198 | OK |
| `poem_hashtags` | 299,992 | 299,992 | OK |
| `follows` | 50,002 | 50,002 | OK |
| `blocks` | 2,501 | 2,501 | OK |
| `poem_likes` | 300,005 | 300,005 | OK |
| `comments` | 100,007 | 100,007 | OK |
| `reposts` | 40,003 | 40,003 | OK |
| `collections` | 0 | 0 | OK |
| `reports` | 3 | 3 | OK |
| `admin_audit_logs` | 2 | 2 | OK |

- **Live FTS Verification (`search_vector @@ plainto_tsquery('simple', 'love')`):** `source=0`, `restored=0` (exact parity)
- **Cleanup:** Ephemeral container (`qafia-restore-drill-*`) and temporary `.dump` file removed automatically by `trap cleanup EXIT INT TERM`.

---

## 6. Git-SHA Rollback Procedure

All SQL migrations in [`apps/api/db/migrations`](../apps/api/db/migrations) follow backward-compatible expand-and-contract rules:

1. **API Rollback (Render):** Open Render -> **Deploys**, locate the previous green deployment by Git SHA, and click **Rollback to this deploy** (never run destructive down-migrations in production).
2. **Web Rollback (Cloudflare Pages):** Open Cloudflare Pages -> **Deployments**, locate the prior known-good deployment, and click **Rollback to this deployment**.
3. **Schema Regression Fix:** Author a forward-fix SQL migration (`NNNNNN_*.up.sql`), verify with `make check` (`testcontainers-go` migration tests) and `make backup-drill`, and deploy forward.
