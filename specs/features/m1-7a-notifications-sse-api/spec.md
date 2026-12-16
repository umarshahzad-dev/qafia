# M1-7a — Realtime Notifications & SSE API

## Assumptions
- **No new SQL migration:** `notifications` and `notification_preferences` tables and indexes (`idx_notifications_recipient_feed`, `idx_notifications_recipient_unread`, `idx_notifications_retention`) already exist in `apps/api/db/migrations/000001_init.up.sql`.
- **Zero new Go dependencies:** Uses existing `github.com/redis/go-redis/v9` Pub/Sub, `github.com/hibiken/asynq`, `github.com/go-chi/chi/v5`, and `github.com/danielgtaylor/huma/v2`.
- **Cross-module integration via interface:** `internal/notifications` exposes a narrow `Emitter` interface (`Emit(ctx, EmitInput)`) and `Publisher` interface (`PublishEvent`, `RevokeUserStream`) so `internal/social` (when present from M1-5a), `internal/ai` (M1-7b), and `internal/auth` (`DeleteMe`) integrate without circular imports. If `internal/social` is already merged when M1-7a is built, wire `Emitter` into `social.Service` in the same slice; otherwise keep `Emitter` ready and tested directly.
- **SSE route mounted on raw `chi`:** `GET /api/v1/events/stream?ticket=<ticket>` mounts directly on `chi.Router` via a new `RegisterRawV1` hook in `platform.Dependencies` so `http.Flusher` / `http.ResponseController` stream cleanly without Huma response buffering, while all JSON routes (`/notifications*`, `/events/ticket`) register on Huma v2 for OpenAPI codegen.
- **Read-time block filtering:** `GET /api/v1/notifications` and `unreadCount` exclude notifications whose non-null `actor_id` has a bidirectional `blocks` relation with the recipient or whose actor account is `suspended`.
- **Fail-open dedupe / fail-closed SSE ticket:** Redis outage during 24h notification dedupe logs a warning and falls back to inserting the notification; Redis outage on `POST /events/ticket` or `GET /events/stream` returns `503 SERVICE_UNAVAILABLE`.

## Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| R1 | **Notification Emit, Preferences & 24h Dedupe** | `notifications.Service.Emit` suppresses self-actions (`actorId == recipientId`) and bidirectionally blocked actors; honors `notification_preferences` (default all `true` when no row exists); applies Redis `SET NX EX 86400` on `notif:dedupe:{recipientId}:{actorId}:{type}:{targetId}` strictly for `poem_liked`, `comment_liked`, `poem_reposted`, `user_followed` (not `comment_created`, `comment_replied`, `ai_job_completed`); inserts UUIDv7 row into `notifications` and publishes `event: notification` to Redis channel `events:user:{recipientId}`. |
| R2 | **List Notifications (`GET /api/v1/notifications`)** | `Auth` + `RateLimitRead`. Cursor-paginated (`?limit=20&cursor=`, max `50`, `>50` returns `422 VALIDATION_ERROR`, bad cursor returns `400 BAD_REQUEST`), ordered `(created_at DESC, id DESC)`. Returns `{ data: NotificationDTO[], unreadCount: int, pagination: { nextCursor, hasMore } }`, joining public actor summary (`id`, `username`, `displayName`, `avatarUrl`) when `actor_id IS NOT NULL`, excluding blocked/suspended actors. |
| R3 | **Mark Read (`POST /api/v1/notifications/{notificationId}/read`, `/read-all`)** | `Auth`. Single `/read` enforces ownership (`recipient_id = actorID`); non-existent or other user's `notificationId` returns `404 NOT_FOUND` (IDOR-safe); idempotently sets `read_at = COALESCE(read_at, NOW())` and returns updated notification + `unreadCount`. `/read-all` sets `read_at = NOW()` for all unread rows of caller and returns `{ data: { markedCount, unreadCount: 0 } }`. |
| R4 | **Notification Preferences (`GET/PATCH /api/v1/notifications/preferences`)** | `Auth`. `GET` returns all 7 booleans (`poemLiked`, `commentCreated`, `commentReplied`, `commentLiked`, `poemReposted`, `userFollowed`, `aiJobCompleted`), defaulting to `true` when no row exists. `PATCH` accepts partial pointer booleans (rejects empty/no-op body with `422 VALIDATION_ERROR`), upserts `notification_preferences`, and returns the full updated DTO. |
| R5 | **Single-Use SSE Ticket (`POST /api/v1/events/ticket`)** | `Auth` + `RateLimitRead`. Generates 32-byte cryptographically random base64url token, stores `sse:ticket:{ticket} -> userId` in Redis with `30s` TTL, returns `201 Created` with `{ data: { ticket, expiresIn: 30 } }`. Never logs ticket value; never exposes JWT in stream URLs. |
| R6 | **Live SSE Stream (`GET /api/v1/events/stream?ticket=...`)** | Atomically redeems ticket via Redis `GETDEL sse:ticket:{ticket}`; missing, expired, or reused ticket returns `401 UNAUTHENTICATED` JSON envelope without starting stream. Valid ticket sets `Content-Type: text/event-stream; charset=utf-8`, `Cache-Control: no-cache, no-transform`, `X-Accel-Buffering: no`, flushes initial `: connected\n\n`, subscribes to `events:user:{userId}`, emits spec-compliant `id:` / `event:` / `data:` frames for `notification` and `ai_job_completed`, sends `: ping\n\n` every `25s` (configurable in tests), closes cleanly on context cancel or `session_revoked` control message (triggered by `DELETE /users/me`). |
| R7 | **90-Day Retention Cleanup Job** | `asynq` periodic task `notifications:cleanup_old` scheduled daily (`30 3 * * *` UTC) in `cmd/worker` deletes `notifications WHERE created_at < NOW() - INTERVAL '90 days'` using `idx_notifications_retention` and logs deleted count. |
| R8 | **Social & Account-Delete Wiring** | If `internal/social` exists on `master`, wire `notifications.Emitter` into follow, poem like, repost, comment, reply, and comment like mutations (best-effort after SQL commit so notification errors never fail social writes). Wire `SSERevoker` into `auth.Service.DeleteMe` to terminate active user SSE streams immediately after commit. |

## Non-Goals
- No AI job creation, Gemini calls, or `ai_job_completed` worker production (covered in M1-7b).
- No frontend `SSEProvider`, `/notifications` screen, or `/settings` Notifications tab (covered in M1-7c).
- No email digests, web push notifications, or WebSockets.
- No changes to `docs/DEFERRED.md` items.

## Ordered Implementation Plan
1. **SQL Queries & `sqlc`:** Create `apps/api/db/queries/notifications.sql` with queries for `InsertNotification`, `ListNotificationsForRecipient` (keyset cursor + block/suspended filter + actor join), `CountUnreadNotifications`, `MarkNotificationRead`, `MarkAllNotificationsRead`, `GetNotificationPreferences`, `UpsertNotificationPreferences`, `DeleteNotificationsOlderThan90Days`. Run `sqlc generate`.
2. **Platform SSE & Task Wiring:**
   - Add `apps/api/internal/platform/sse.go`: `SSEBroker` wrapping `*redis.Client` (`IssueTicket`, `RedeemTicket`, `PublishEvent`, `RevokeUser`, `StreamHandler` with configurable heartbeat default `25s`).
   - Update `apps/api/internal/platform/server.go`: add optional `RegisterRawV1 func(r chi.Router)` on `Dependencies` mounted under `/api/v1` (preserving CORS/RequestID/Recoverer middleware while excluding `1 MB` JSON body-limit interference on `GET`).
   - Update `apps/api/internal/platform/tasks.go`: add `TaskTypeNotificationsCleanup = "notifications:cleanup_old"`, `NotificationsCleaner func(ctx context.Context) (int64, error)` in `WorkerHandlers`, and handler wiring in `NewWorkerMuxWithHandlers`.
3. **Notifications Domain Package (`apps/api/internal/notifications/`):**
   - `service.go`: `Emitter` interface, `Service` (`Emit`, `List`, `MarkRead`, `MarkAllRead`, `GetPreferences`, `UpdatePreferences`, `CleanupOld`), cursor encode/decode (`(created_at, id)` base64url), 24h Redis `SET NX` dedupe, preference gate, block/self-action guards, and `SSEBroker` fan-out.
   - `handler.go`: Huma v2 route registration for `/notifications`, `/notifications/{notificationId}/read`, `/notifications/read-all`, `/notifications/preferences` (`GET`/`PATCH`), `/events/ticket` (`POST`), plus raw chi route helper for `/events/stream`.
4. **Auth, Social, API & Worker Wiring:**
   - Add optional `WithSSERevoker(func(ctx context.Context, userID uuid.UUID) error)` hook to `apps/api/internal/auth/service.go` invoked in `DeleteMe` after commit.
   - If `apps/api/internal/social/` exists, inject `notifications.Emitter` into `social.Service` for the 6 social notification types.
   - Wire `SSEBroker` and `notifications.Service` in `apps/api/cmd/api/main.go` (both live server and `exportOpenAPI`).
   - Wire `NotificationsCleaner` and daily `30 3 * * *` cron registration in `apps/api/cmd/worker/main.go`.
5. **Codegen & Docs Sync:**
   - Run `make gen` to regenerate `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
   - Update `specs/codebase-map.md` (add `internal/notifications/` to `apps/api/` entry) and `specs/roadmap.md` (`[x]` on M1-7a after passing).
6. **Tests (`apps/api/internal/notifications/notifications_test.go`, `apps/api/internal/platform/sse_test.go`):**
   - Real Postgres + Redis `testcontainers-go` integration tests covering R1–R8.

## Verification Checklist
- **Targeted iteration checks:**
  - `go test -race -v ./internal/platform -run TestSSE`
  - `go test -race -v ./internal/notifications/...`
- **Codegen check:** `make gen` produces clean `openapi.yaml` and `packages/api-client` with zero uncommitted drift.
- **Final gate command:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`).
- **Runtime / MCP smoke check:** **Not warranted** (pure Go API/worker slice; full browser/SSE end-to-end verification runs in M1-7c).
- **Minimal manual checks:**
  - Confirm `GET /api/v1/events/stream?ticket=<ticket>` emits `: connected`, live `notification` event on Redis publish, `: ping` heartbeat, and returns `401` on ticket reuse.
