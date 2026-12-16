# M1-5a — Social Graph, Engagement, Blocks & Reports API

## Assumptions
- **Zero schema changes:** All required tables (`follows`, `blocks`, `poem_likes`, `reposts`, `comments`, `comment_likes`, `reports`) and partial/composite indexes already exist from M0-2 (`specs/data-model.md`). No new SQL migrations are needed.
- **Shared pagination schema:** Move `PaginationDTO`, `Cursor`, `EncodeCursor`, `DecodeCursor`, and `ValidatePageLimit` into `apps/api/internal/platform/pagination.go` (and type-alias/re-export in `internal/poems`) so Huma emits a single `PaginationDTO` OpenAPI schema across `poems`, `collections`, and `social`.
- **Self-action & block visibility errors:** Self-follow and self-block return `403 FORBIDDEN`; self-report (`targetType = "user"`) returns `422 VALIDATION_ERROR` (`fields.targetId`). Missing, suspended, unpublished/hidden, or bidirectionally blocked targets return `404 NOT_FOUND` on all reads and social mutations (follow/unfollow, like/unlike, repost/unrepost, comment reads/writes/likes) to avoid leaking block status.
- **Unblock idempotency:** `DELETE /api/v1/users/{userId}/block` deletes `(actor, target)` and returns `200 OK` `{ blocked: false }` even if no block row existed (prevents stale-UI errors).
- **Reporting blocked targets:** `POST /api/v1/reports` validates target existence and public visibility (`active` user, `published` non-hidden poem, non-hidden non-anonymized comment on a published poem) without blocking reports when the reporter has already blocked the target.
- **Deadlock-free dual-user locking:** Any transaction mutating two `users` rows (`follow`, `unfollow`, `block`) locks both user rows in deterministic ascending UUID order (`ORDER BY id ASC FOR UPDATE`) before touching `follows`/`blocks` and updating `followers_count`/`following_count`.
- **Comment anonymization count rule:** Consistent with `specs/data-model.md` §7.2 and M1-1b `auth.sql`, anonymizing a top-level comment with replies (`parent_id IS NULL AND replies_count > 0`) sets `author_id = NULL`, `is_deleted_author = TRUE`, `content = '[deleted]'`, clears its `comment_likes` and resets `likes_count = 0`, and keeps `poems.comments_count` unchanged. Hard-deleting a leaf top-level comment decrements `poems.comments_count` by 1; hard-deleting a reply decrements both parent `comments.replies_count` and `poems.comments_count` by 1.
- **No notifications yet:** Notification writes, 24h Redis dedupe, and SSE fan-out belong strictly to M1-7a and are not stubbed here.

## Requirements

| ID | Capability | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | Social Write Rate Limiter | Add `platform.RateLimitSocialWrite` (`60 req / 1 min` per User ID, `FailOpen`) in `internal/platform/ratelimit.go`; enforce on all 14 write endpoints in this slice and `platform.RateLimitRead` (`60 req / 1 min` per User ID or IP) on all 5 read endpoints; exceeding limit returns `429 RATE_LIMITED` with `Retry-After` header. |
| **R2** | Atomic Idempotent Follow / Unfollow | `POST /api/v1/users/{userId}/follow` (`VerifiedAuth`) and `DELETE /api/v1/users/{userId}/follow` (`Auth`) execute `INSERT ... ON CONFLICT DO NOTHING RETURNING 1` / `DELETE ... RETURNING 1` inside a transaction with deterministic `users` row locking; counters (`following_count`, `followers_count`) change strictly by inserted/deleted row count (`0` or `1`); repeated calls return `200 OK` `{ following, followersCount }` with zero drift; self-follow returns `403 FORBIDDEN`; missing/suspended/blocked target returns `404 NOT_FOUND`. |
| **R3** | Followers & Following Lists | `GET /api/v1/users/{username}/followers` and `GET /api/v1/users/{username}/following` (`OptionalAuth`) return cursor-paginated `UserSummaryDTO[]` (`limit` 1..50, default 20; ordered `f.created_at DESC, user_id DESC`) without `email` or `password_hash`, including viewer `isFollowing`; return `404 NOT_FOUND` if target user is missing, suspended, or bidirectionally blocked with viewer; exclude suspended accounts and accounts bidirectionally blocked with viewer. |
| **R4** | Atomic Idempotent Poem Like & Repost | `POST/DELETE /api/v1/poems/{poemId}/like` and `POST/DELETE /api/v1/poems/{poemId}/repost` (`VerifiedAuth` on `POST`, `Auth` on `DELETE`) enforce published + non-hidden + active author + non-blocked (`404` otherwise); use `INSERT ... ON CONFLICT DO NOTHING RETURNING 1` / `DELETE ... RETURNING 1` inside a single SQL transaction to update `poems.likes_count` / `poems.reposts_count` atomically; return `200 OK` `{ liked, likesCount }` / `{ reposted, repostsCount }`. |
| **R5** | Depth-2 Comment Thread Reads & Create | `GET /api/v1/poems/{poemId}/comments` (`OptionalAuth`) returns cursor-paginated top-level comments (`parent_id IS NULL AND is_hidden = FALSE`, ordered `created_at ASC, id ASC`), preserving `is_deleted_author = TRUE` placeholders while filtering out suspended/blocked non-null authors and setting viewer `isLiked`. `GET /api/v1/comments/{commentId}/replies` (`OptionalAuth`) returns cursor-paginated depth-2 replies (`created_at ASC, id ASC`) with the same visibility/block filters (`404` if parent is missing, hidden, depth-2, or blocked). `POST /api/v1/poems/{poemId}/comments` (`VerifiedAuth`) validates NFC-trimmed `content` (1..1,000 runes -> `422`), resolves `parentId` to root parent when targeting a depth-2 reply (setting `reply_to_user_id = target.author_id` and verifying root parent is visible/unblocked), atomically increments `poems.comments_count` and (for replies) root `comments.replies_count`, and returns `201 Created` `CommentDTO`. |
| **R6** | Comment Edit, Delete & Comment Likes | `PATCH /api/v1/comments/{commentId}` (`Auth`) enforces owner-only (`403` for non-owners; `404` if missing/hidden/anonymized/blocked) and 1..1,000-rune `content`, returning `200 OK` `CommentDTO`. `DELETE /api/v1/comments/{commentId}` (`Auth`) allows comment owner OR poem author (`403` otherwise; `404` if missing/hidden/blocked): anonymizes top-level comments with `replies_count > 0` (clearing `comment_likes` and `likes_count = 0`), hard-deletes leaf comments/replies with exact `replies_count`/`comments_count` decrements, and returns `204 No Content`. `POST/DELETE /api/v1/comments/{commentId}/like` (`VerifiedAuth` on `POST`, `Auth` on `DELETE`) enforces visible non-anonymized non-blocked comment (`404` otherwise), updates `comments.likes_count` atomically, and returns `200 OK` `{ liked, likesCount }`. |
| **R7** | Bidirectional Blocks & Blocked List | `POST /api/v1/users/{userId}/block` (`Auth`) rejects self-block (`403`), verifies target exists (`404` if not), locks both users in ascending UUID order, atomically inserts into `blocks`, deletes any outgoing and incoming `follows` rows, decrements `followers_count`/`following_count` strictly by deleted counts, and returns `200 OK` `{ blocked: true }`. `DELETE /api/v1/users/{userId}/block` (`Auth`) deletes the block idempotently and returns `200 OK` `{ blocked: false }`. `GET /api/v1/users/me/blocks` (`Auth`) returns cursor-paginated `BlockedUserDTO[]` ordered `b.created_at DESC, b.blocked_id DESC`. Bidirectional block visibility is verified across `users`, `poems`, `collections`, and `social` endpoints. |
| **R8** | Safety Reports | `POST /api/v1/reports` (`VerifiedAuth`) validates `targetType` (`poem\|comment\|user`), `targetId` (UUID), `reason` (`spam\|harassment\|hate_speech\|copyright\|impersonation\|other`), `details` (0..500 runes after NFC trim), rejects self-user reports (`422`), verifies target exists and is active/visible (`404` otherwise), inserts `reports` (`status = 'open'`), and returns `201 Created` `ReportDTO`. |
| **R9** | Parallel-Load Concurrency & AuthZ Tests | Real `testcontainers-go` Postgres + Redis integration suite proves: (a) 20-goroutine parallel identical/toggle bursts on poem likes, reposts, comment likes, and follows produce zero counter drift and zero negative values; (b) concurrent mutual follows (`A->B`, `B->A`) plus simultaneous `block` complete with zero deadlocks, exact counters, and severed follows; (c) concurrent reply creation + parent deletion preserves thread consistency and exact counts; (d) unverified-email (`403 EMAIL_NOT_VERIFIED`), IDOR/non-owner edit/delete (`403`), cross-poem `parentId` (`404`), and bidirectional block hiding (`404` + list exclusion) all pass. |
| **R10** | Contract & Client Codegen Sync | Wire `social.RegisterRoutes` in `cmd/api/main.go` (both live router and `--export-openapi`), run `make gen`, and export clean TypeScript aliases for the new social DTOs in `packages/api-client/src/index.ts`. |

## Non-Goals
- No Web UI components or screens (deferred to M1-5b).
- No notification records, Redis 24h dedupe, or SSE event publishing (deferred to M1-7a).
- No `/admin/reports`, content hiding, user suspension, or `admin_audit_logs` endpoints (deferred to Milestone 2).
- No User Mute or Moderator/Appeals workflows (Parking Lot in `docs/DEFERRED.md`).

## Ordered Implementation Plan

1. **Shared pagination & rate-limit rule (`apps/api/internal/platform/`):**
   - Create `apps/api/internal/platform/pagination.go` with `PaginationDTO`, `Cursor`, `EncodeCursor`, `DecodeCursor`, and `ValidatePageLimit` (default 20, max 50).
   - Update `apps/api/internal/poems/cursor.go` to type-alias/delegate to `platform` so `poems` keeps identical behavior and OpenAPI emits one `PaginationDTO`.
   - Add `RateLimitSocialWrite` (`Group: "social_write"`, `Limit: 60`, `Window: time.Minute`, `FailMode: FailOpen`) to `apps/api/internal/platform/ratelimit.go`.
2. **SQL queries & `sqlc` generation (`apps/api/db/queries/social.sql`):**
   - Add `sqlc` queries for:
     - Deterministic dual-user locking (`LockUsersForUpdateByIDs`), user lookup/block checks.
     - Atomic `InsertFollow`, `DeleteFollow`, `IncrementUserFollowingCount`, `IncrementUserFollowersCount`, `DecrementUserFollowingCount`, `DecrementUserFollowersCount`, `ListFollowersByUser`, `ListFollowingByUser`.
     - Poem visibility lookup (`GetPoemForSocialAction`), atomic `InsertPoemLike`, `DeletePoemLike`, `IncrementPoemLikesCount`, `DecrementPoemLikesCount`, `InsertRepost`, `DeleteRepost`, `IncrementPoemRepostsCount`, `DecrementPoemRepostsCount`.
     - Comment lookup/lock (`GetCommentWithPoemForUpdate`, `GetCommentDetailByID`, `GetParentCommentForReply`), `ListTopLevelCommentsByPoem`, `ListRepliesByParentComment`, `CreateComment`, `UpdateCommentContent`, `AnonymizeComment`, `DeleteCommentLikesByCommentID`, `DeleteCommentByID`, `IncrementPoemCommentsCount`, `DecrementPoemCommentsCount`, `IncrementCommentRepliesCount`, `DecrementCommentRepliesCount`, atomic `InsertCommentLike`, `DeleteCommentLike`, `IncrementCommentLikesCount`, `DecrementCommentLikesCount`.
     - Atomic `InsertBlock`, `DeleteBlock`, `ListBlockedUsersByBlocker`.
     - Report target existence checks (`CheckReportableUser`, `CheckReportablePoem`, `CheckReportableComment`) and `CreateReport`.
   - Run `sqlc generate` (via `make gen` after route registration).
3. **Social domain service (`apps/api/internal/social/`):**
   - Create `apps/api/internal/social/types.go` (`UserSummaryDTO`, `FollowStateDTO`, `LikeStateDTO`, `RepostStateDTO`, `BlockStateDTO`, `BlockedUserDTO`, `CommentUserDTO`, `CommentDTO`, `ReportDTO`, list results, inputs, validation helpers).
   - Create `apps/api/internal/social/service.go` (Follow, Unfollow, ListFollowers, ListFollowing, LikePoem, UnlikePoem, RepostPoem, UnrepostPoem, BlockUser, UnblockUser, ListBlockedUsers, CreateReport).
   - Create `apps/api/internal/social/comments.go` (ListPoemComments, ListCommentReplies, CreateComment with depth-2 flattening, EditComment, DeleteComment with leaf-delete vs anonymize, LikeComment, UnlikeComment).
   - Create `apps/api/internal/social/handler.go` (`RegisterRoutes` registering all 19 Huma operations with exact HTTP statuses, auth middlewares, and `RateLimitSocialWrite` / `RateLimitRead`).
4. **API wiring, codegen & client aliases:**
   - Wire `social.NewService` and `social.RegisterRoutes` in `apps/api/cmd/api/main.go` (both `run` and `exportOpenAPI`).
   - Run `make gen` to regenerate `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
   - Export new DTO aliases (`UserSummary`, `FollowState`, `LikeState`, `RepostState`, `BlockState`, `BlockedUser`, `CommentUser`, `Comment`, `Report`) in `packages/api-client/src/index.ts`.
5. **Unit, integration & concurrency tests (`apps/api/internal/social/social_test.go`):**
   - Pure unit tests for comment content / report validation, cursor parsing, and depth-2 resolution rules.
   - `testcontainers-go` Postgres + Redis HTTP integration tests covering all 19 endpoints, auth/verified gates, IDOR, cross-poem parent rejection, bidirectional block visibility across `users`/`poems`/`collections`/`social`, rate-limit `429`, and parallel goroutine load tests (likes, reposts, follows, mutual follow + block deadlock test, comment likes, reply + parent delete).
6. **Docs update:**
   - Add `internal/social/` and `db/queries/social.sql` to `specs/codebase-map.md`.

## Verification Checklist
- **Targeted iteration:** `go test -race -v ./internal/social ./internal/platform ./internal/poems ./internal/users`
- **Codegen check:** `make gen` followed by `git status` verifying `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts` are cleanly updated.
- **Final gate:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`).
- **Runtime / MCP smoke check:** Not warranted (pure Go API/DB/Redis slice; no Web UI changes).
- **Manual checks:** None beyond automated `testcontainers-go` + `make check` verification.
