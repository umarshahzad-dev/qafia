# Qafia — Delivery Roadmap

> Active milestone is broken into small vertical slices (~5–8 files each). Future milestones stay grouped at feature level until `/spec-feature` slices them when reached. Never implement anything from `docs/DEFERRED.md`.

## Milestone 0: Foundation, Schema & Tooling (Active)

- [x] **M0-1 — Repo Scaffold, Docker Compose, Makefile & CI:** Initialize `apps/api` (Go 1.23+, `chi`, `huma/v2`), `apps/web` (React 19, Vite, TS strict, Tailwind v4, Biome), `packages/api-client`, `.env.example`, `docker-compose.yml` (`postgres`, `redis`, `minio`, `mailpit`, `api`, `worker`, `web`), `Makefile` (`up`, `gen`, `check`, `e2e`, `promote-admin`), and GitHub Actions CI (`golangci-lint`, `govulncheck`, `go test -race`, `biome`, `pnpm audit`).
- [x] **M0-2 — PostgreSQL 16 Schema, Migrations & `sqlc`:** Create `golang-migrate` SQL migrations implementing `specs/data-model.md` (all tables, constraints, `pg_trgm`, GIN/partial indexes, `languages` seed), configure `sqlc`, and add `testcontainers-go` migration verification tests.
- [ ] **M0-3a — Platform Core, Custom Error Envelope, Ops & CLI:** Wire `internal/platform` (`config`, `db`, `redis`, `s3`, `mail`, `slog`, `X-Request-ID`, CORS/security/body-limit middleware, custom Huma error envelope, Prometheus `/metrics`), serve `/healthz`, `/readyz`, `/metrics`, and `GET /api/v1/languages`, implement `--export-openapi` and `--promote-admin` (`Makefile` target), and verify with `testcontainers-go` Postgres + Redis tests.
- [ ] **M0-3b — OpenAPI Codegen, `@qafia/api-client` & Minimal Web Shell:** Wire `make gen` (`sqlc` + `--export-openapi` -> `packages/api-client` via `openapi-typescript` + `openapi-fetch`), set up React Router v7 + TanStack Query + Ink & Parchment theme tokens (`light`/`dark`/`system`), boot responsive minimal Web shell rendering live `/api/v1/languages` (4 UI states) plus `/terms` and `/privacy` routes.

## Milestone 1: Core MVP Platform (Slice via `/spec-feature` once M0 is complete)

- **Auth Core & Security:** Email/password register (13+ consent, Argon2id, anti-enumeration), login (15m in-memory JWT + 7d rotating `HttpOnly` cookie w/ family reuse detection + CSRF/Origin checks), logout, `/auth/me`, Redis sliding-window rate limiter, IDOR/reuse tests.
- **Auth Verification, Recovery, OAuth & Hybrid Delete:** Mailpit/Resend `EmailSender` via `asynq`, email verification + verified-action gate, forgot/reset/change password, Google OAuth (dual-verified E1 linking + onboarding), step-up Hybrid `DELETE /users/me`, and Web auth screens.
- **Profiles, Language Preferences & Presigned Media:** Public `/users/{username}`, profile/username/theme updates, 3-tier language preferences, presigned MinIO/S3 avatar & cover uploads with server magic-byte validation + orphan cleanup job, Settings UI.
- **Pure Go Text Normalizer & Prosody Engine:** `internal/textnorm` (5-language NFC, Turkish `İ/ı`, Arabic/Urdu folding, Bengali normalization, script detector) and `internal/prosody` (`en`, `ur`, `tr`, `bn`) verified against `>= 60` hand-labeled test poems in CI.
- **Poetry Lifecycle, Collections & RTL Editor:** Draft/publish/unpublish/archive/delete APIs, auto-adding unpublished language, hashtags, Collections (chapbooks), distraction-free RTL Web editor with self-hosted per-script fonts, `/p/:poemId` reader, and client-side PNG Shareable Poem Card export.
- **Social Graph, Engagement, Blocks & Reports:** Idempotent atomic Likes, depth-2 nested Comments + CommentLikes, Follows, Reposts, bidirectional Blocks (auto-severing follows), Reports, and parallel-load concurrency integration tests.
- **Feeds, Explore, Trending, Writers & Multilingual Search:** Ranked `For You` feed (`anchor_ts` keyset + 30-day archive fallback), `Following` feed, `/explore/:lang`, 15-min `asynq` 24h Trending cache, `GET /discover/writers`, 5-language FTS + `pg_trgm` Search, and Web discovery UIs.
- **Realtime Notifications (SSE) & Async Gemini AI:** Notifications + preferences + 24h anti-spam dedupe + 90-day retention job + single-use SSE ticket stream; async Gemini literary analysis (`10/day`, cached hit short-circuit) & draft generation (`5/day`) via `asynq` with strict schema validation, 30s timeout, 3 retries -> DLQ, `is_stale` on edit, and fault-injection tests.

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