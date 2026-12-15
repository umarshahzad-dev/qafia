# Qafia — Delivery Roadmap

> Active milestone is broken into small vertical slices (~5–8 files each). Future milestones stay grouped at feature level until `/spec-feature` slices them when reached. Never implement anything from `docs/DEFERRED.md`.

## Milestone 0: Foundation, Schema & Tooling (Complete)

- [x] **M0-1 — Repo Scaffold, Docker Compose, Makefile & CI:** Initialize `apps/api` (Go 1.23+, `chi`, `huma/v2`), `apps/web` (React 19, Vite, TS strict, Tailwind v4, Biome), `packages/api-client`, `.env.example`, `docker-compose.yml` (`postgres`, `redis`, `minio`, `mailpit`, `api`, `worker`, `web`), `Makefile` (`up`, `gen`, `check`, `e2e`, `promote-admin`), and GitHub Actions CI (`golangci-lint`, `govulncheck`, `go test -race`, `biome`, `pnpm audit`).
- [x] **M0-2 — PostgreSQL 16 Schema, Migrations & `sqlc`:** Create `golang-migrate` SQL migrations implementing `specs/data-model.md` (all tables, constraints, `pg_trgm`, GIN/partial indexes, `languages` seed), configure `sqlc`, and add `testcontainers-go` migration verification tests.
- [x] **M0-3a — Platform Core, Custom Error Envelope, Ops & CLI:** Wire `internal/platform` (`config`, `db`, `redis`, `s3`, `mail`, `slog`, `X-Request-ID`, CORS/security/body-limit middleware, custom Huma error envelope, Prometheus `/metrics`), serve `/healthz`, `/readyz`, `/metrics`, and `GET /api/v1/languages`, implement `--export-openapi` and `--promote-admin` (`Makefile` target), and verify with `testcontainers-go` Postgres + Redis tests.
- [x] **M0-3b — OpenAPI Codegen, `@qafia/api-client` & Minimal Web Shell:** Wire `make gen` (`sqlc` + `--export-openapi` -> `packages/api-client` via `openapi-typescript` + `openapi-fetch`), set up React Router v7 + TanStack Query + Ink & Parchment theme tokens (`light`/`dark`/`system`), boot responsive minimal Web shell rendering live `/api/v1/languages` (4 UI states) plus `/terms` and `/privacy` routes.

## Milestone 1: Core MVP Platform (Active)

- [ ] **M1-1a — Auth Core API & Rate Limiter:** Redis sliding-window rate limiter; Argon2id + 15m JWT + `OptionalAuth`/`Auth`/`VerifiedAuth`/`Cookie+CSRF` middleware; `POST /auth/register`, `/auth/login`, `/auth/refresh` (rotation + family reuse detection), `/auth/logout`, `GET /auth/me`; reuse/IDOR/rate-limit integration tests.
- [ ] **M1-1b — Auth Verification, Recovery, Google OAuth & Hybrid Delete API:** `asynq` email jobs (Mailpit/Resend); `POST /auth/verify-email`, `/auth/resend-verification`, `/auth/forgot-password`, `/auth/reset-password`, `/auth/change-password`, `/auth/google` (dual-verified E1 linking + `422 ONBOARDING_REQUIRED`); step-up Hybrid `DELETE /users/me` + async S3 key cleanup.
- [ ] **M1-1c — Web Auth Provider & Auth Screens:** `AuthProvider` (in-memory JWT + silent `/auth/refresh` with `X-Requested-With`), unverified-email sticky banner, `/login`, `/register`, `/forgot-password`, `/reset-password`, `/verify-email`, Google sign-in + onboarding form.
- [ ] **M1-2a — Profiles, Language Preferences & Presigned Media API:** `GET /users/{username}`, `PATCH /users/me`, `PATCH /users/me/username`, `PUT /users/me/languages`, `POST /media/presign`, `POST /media/{mediaId}/confirm` (512B magic-byte check), daily `asynq` orphan media cleanup job.
- [ ] **M1-2b — Web App Shell, Profile & Settings UI:** Responsive 3-column desktop / mobile nav shell, `/u/:username` public profile, `/settings` (`Profile & Media`, `Languages`, `Account & Security`, `Appearance`).
- [ ] **M1-3 — Pure Go Text Normalizer & Prosody Engine:** Zero-DB/network `internal/textnorm` (5-lang NFC, Turkish `İ/ı`, Arabic/Urdu folding, Bengali nukta/ZWJ, script detector) + `internal/prosody` (`en`, `ur`, `tr`, `bn`) verified in CI against `>= 60` labeled poems in `internal/prosody/testdata/`.
- [ ] **M1-4a — Poems Lifecycle & Hashtags API:** `POST /poems/detect-language`, `POST /poems`, `GET /poems/mine`, `GET /poems/{poemId}`, `PATCH /poems/{poemId}` (re-runs prosody + sets AI `is_stale = true`), `/publish` (auto-adds missing language), `/unpublish`, `/archive`, `DELETE /poems/{poemId}`, `GET /users/{username}/poems`, hashtags, atomic `poems_count`.
- [ ] **M1-4b — Collections (Chapbooks) API & Web UI:** `POST/GET/PATCH/DELETE /collections`, `GET /users/{username}/collections`, idempotent add/remove poems (max 50/user), `/collections/:collectionId` & profile Collections tab.
- [ ] **M1-4c — Web RTL Editor, Poem Reader & Share Card:** Self-hosted `@fontsource` per-script fonts (`en`, `tr`, `ur`, `ar`, `bn`), `/write` & `/write/:poemId` RTL editor (`sessionStorage` backup, script chip, live prosody), `/p/:poemId` reader + Prosody panel, client-side Canvas PNG Share Card (`1080x1350` & `1200x630`).
- [ ] **M1-5a — Social Graph, Engagement, Blocks & Reports API:** Atomic idempotent Follow, Poem Like, Repost; depth-2 Comments + CommentLikes (leaf-delete vs anonymize); bidirectional Blocks (atomic follow severing + visibility filter), `GET /users/me/blocks`, `GET /users/{username}/followers|following`, `POST /reports`; parallel-load concurrency tests.
- [ ] **M1-5b — Web Social Interactions, Comments & Safety UI:** Optimistic Like/Repost/Follow controls, depth-2 Comment thread + reply/edit/delete on `/p/:poemId`, Block/Report modals, `/settings` Blocked Users tab.
- [ ] **M1-6a — Feeds, Explore, Trending, Writers & Search API:** Ranked `GET /feeds/for-you` (`anchor_ts` keyset + 30d archive fallback), `GET /feeds/following`, `GET /explore`, 15-min `asynq` 24h Trending cache + `GET /trending`, `GET /discover/writers`, `GET /search` (5-lang FTS + `pg_trgm`, block-filtered).
- [ ] **M1-6b — Web Discovery UI (Feeds, Explore, Trending, Writers & Search):** `/` Home (`For You` & `Following` + guest banner), `/explore` & `/explore/:lang`, `/search` (350ms debounce), right context rail (Trending hashtags + Suggested Writers).
- [ ] **M1-7a — Realtime Notifications & SSE API:** Notification writes + 24h Redis `SET NX` dedupe + preferences; `GET /notifications`, `/read`, `/read-all`, `GET/PATCH /notifications/preferences`; `POST /events/ticket` + `GET /events/stream?ticket=...` (Redis Pub/Sub + 25s `: ping`); 90-day retention cleanup job.
- [ ] **M1-7b — Async Gemini AI Pipeline API:** `AIProvider` + Gemini adapter (30s timeout, strict schema check, 3 retries -> DLQ); `POST /poems/{poemId}/ai-analysis` (`200` cached hit / `202` queued, `10/day`), `POST /ai/generate` (`5/day`), `GET /ai/jobs/{jobId}` (owner-only), `GET /ai/jobs`, SSE completion event, fault-injection tests.
- [ ] **M1-7c — Web Notifications, Live SSE & AI Panels UI:** `SSEProvider` (ticket stream, live unread badge, AI job updates), `/notifications`, `/settings` Notifications tab, AI Analysis panel on `/p/:poemId` (with stale badge), AI Draft drawer in `/write`.

## Milestone 2: Hardening, Lightweight Admin & CV Benchmarks (Slice once M1 is complete)

- **Lightweight Admin Moderation & Audit Logs:** Protected `/admin/reports` API & Web page, hide/unhide poem/comment, suspend/unsuspend user (with refresh revocation), immutable `admin_audit_logs`.
- **Arabic (`ar`) Prosody Module:** Classical Arabic *qafiya* end-rhyme extraction in `internal/prosody` with labeled corpus evaluation.
- **Scale Benchmarks, Search Eval & Free-Tier Live Deploy:** `cmd/seed` (100k+ poems, 5k users), `k6` + `EXPLAIN ANALYZE` proving `For You` `p95 < 100ms` and Search `p95 < 150ms`, 50-query multilingual search precision/recall eval, Playwright E2E suite, free-tier live deployment, and benchmark `README.md`.

## Parking Lot (Do Not Implement — Tracked in `docs/DEFERRED.md`)

- React Native / Expo mobile app
- Live Majlis (WebRTC audio/video, live rooms, live captions/transcription)
- Asynchronous audio poem recitations (60–180s voice clips)
- Paid boosts, payments, entitlements, and webhooks
- Facebook OAuth & Admin TOTP MFA
- User Mute, external `publishedWorks` links, and full Moderator/Appeals workflow
- Full non-English UI chrome i18n translations & Persian (`fa`)
- Print-ready PDF chapbook export & poet patronage/tipping