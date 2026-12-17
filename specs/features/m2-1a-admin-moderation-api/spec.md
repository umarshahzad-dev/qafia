# Feature Spec — M2-1a: Admin Moderation & Audit Logs API

- **Slice:** `M2-1a` (`specs/roadmap.md`)
- **Branch:** `feat/m2-1a-admin-moderation-api`
- **Scope Type:** Pure backend API + `sqlc` + OpenAPI/TS client codegen (no UI changes; Web Admin UI is `M2-1b`)

## 1. Inline Assumptions

- **Zero DB migrations:** `reports`, `admin_audit_logs`, `poems.is_hidden`, `comments.is_hidden`, `users.status`, and supporting indexes (`idx_reports_open_queue`, `idx_reports_target`, `idx_admin_audit_logs_recent`) already exist in `000001_init.up.sql`.
- **Existing auth guards reused:** `auth.RequireAdmin` (`apps/api/internal/auth/middleware.go`) and `403 ACCOUNT_SUSPENDED` checks in `auth.Service` (`AuthenticateAccessToken`, `Login`, `Refresh`, `Me`, `GoogleAuth`, `ResendVerification`, `ResetPassword`, `ChangePassword`) already exist and remain the single auth source of truth.
- **Suspension revokes everything immediately:** Transitioning a user to `suspended` atomically bumps `users.token_version = token_version + 1` (invalidating pre-suspension JWTs even if later unsuspended), revokes all active `refresh_tokens` (`RevokeAllUserRefreshTokens`), and calls `sseBroker.RevokeUserStream` post-commit (best-effort).
- **Strict no-op rejection (`409 CONFLICT`):** Re-resolving a closed report (`resolved`/`dismissed`) or setting `isHidden`/`status` to its current value returns `409 CONFLICT` (zero duplicate audit rows, zero counter drift).
- **Admin protection (`403 FORBIDDEN`):** Admins cannot suspend/unsuspend themselves (`actorID == userId`) or modify the status of any user with `role = 'admin'`.
- **Counter scope:** `hide_poem`/`unhide_poem` atomically updates `users.poems_count` strictly when `poem.status = 'published'`. `hide_comment`/`unhide_comment` leaves `poems.comments_count` and `comments.replies_count` unchanged (matches `specs/data-model.md §7.1`).
- **Global lock ordering (`specs/lessons.md`):** Poem visibility locks `poems -> users`; user status locks `users -> refresh_tokens`.
- **Rate limiting:** Admin reads use `platform.RateLimitRead` (60/min); admin writes use `platform.RateLimitSocialWrite` (60/min), both keyed by `principal.UserID`.
- **No PII bloat:** `AdminUserRefDTO` omits `email` and `password_hash`.

## 2. Requirements (`R1..R7`)

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **Admin RBAC & Suspension Gate** | All 6 `/api/v1/admin/*` endpoints apply `auth.RequireAdmin(authSvc)` plus rate limiting. Unauthenticated -> `401 UNAUTHENTICATED`; `role='user'` -> `403 FORBIDDEN`; `status='suspended'` (including a suspended admin) -> `403 ACCOUNT_SUSPENDED`. |
| **R2** | **Paginated Report Queue (`GET /api/v1/admin/reports`)** | Accepts `?status=open\|resolved\|dismissed` (default `open`), `?limit=20` (`1..50`), `?cursor=`. Invalid `status` or `limit` -> `422 VALIDATION_ERROR`; malformed cursor -> `400 BAD_REQUEST`. Ordering: `status=open` -> FIFO (`created_at ASC, id ASC`); `resolved`/`dismissed` -> newest-first (`COALESCE(resolved_at, created_at) DESC, id DESC`). Uses `platform.PaginationDTO` (`EncodeCursor`/`DecodeCursor`/`ValidatePageLimit`). Each item includes `reporter`, `resolvedBy`, and `target` preview (`exists` + typed `poem`/`comment`/`user` summary including live `isHidden`/`status` so hidden/suspended targets remain inspectable). |
| **R3** | **Resolve / Dismiss Report (`POST /api/v1/admin/reports/{reportId}/resolve`)** | Validates `{ resolution: "resolved"\|"dismissed", reason: 1..500 trimmed runes }`. Invalid UUID -> `400 BAD_REQUEST`; invalid body -> `422 VALIDATION_ERROR`; missing report -> `404 NOT_FOUND`; report status != `open` -> `409 CONFLICT`. Inside 1 SQL tx: locks report `FOR UPDATE`, updates `status`, `resolved_by = adminID`, `resolution_note = reason`, `resolved_at = NOW()`, and inserts `admin_audit_logs` (`action = resolve_report\|dismiss_report`, `target_type = 'report'`, `target_id = reportId`, `report_id = reportId`, `reason`). Returns `200 OK` with updated `AdminReportDTO`. |
| **R4** | **Poem Visibility & Atomic `poems_count` (`POST /api/v1/admin/poems/{poemId}/visibility`)** | Validates `{ isHidden: bool, reason: 1..500 trimmed runes, reportId?: uuid }`. Invalid path UUID -> `400 BAD_REQUEST`; invalid body -> `422 VALIDATION_ERROR`; missing poem or missing non-empty `reportId` -> `404 NOT_FOUND`; `poem.is_hidden == isHidden` -> `409 CONFLICT`. Inside 1 SQL tx (lock order `poems -> users`): updates `poems.is_hidden` + `updated_at`; if `poem.status == 'published'`, atomically decrements (`isHidden=true`) or increments (`isHidden=false`) `users.poems_count`; inserts `admin_audit_logs` (`hide_poem` \| `unhide_poem`, `target_type='poem'`, `target_id=poemId`, `report_id`, `reason`). Draft/archived poems toggle `is_hidden` without modifying `users.poems_count`. Public `GET /poems/{poemId}` and feeds exclude hidden poems (`404` on direct read). |
| **R5** | **Comment Visibility (`POST /api/v1/admin/comments/{commentId}/visibility`)** | Validates `{ isHidden: bool, reason: 1..500 trimmed runes, reportId?: uuid }`. Same error codes as R4 (`400`/`422`/`404`/`409`). Inside 1 SQL tx: locks comment `FOR UPDATE`, updates `comments.is_hidden` + `updated_at`, leaves `poems.comments_count` and `comments.replies_count` unchanged, inserts `admin_audit_logs` (`hide_comment` \| `unhide_comment`, `target_type='comment'`, `target_id=commentId`, `report_id`, `reason`). Hidden comments are excluded from public comment/reply reads. |
| **R6** | **User Status & Full Revocation (`POST /api/v1/admin/users/{userId}/status`)** | Validates `{ status: "active"\|"suspended", reason: 1..500 trimmed runes, reportId?: uuid }`. Invalid path UUID -> `400 BAD_REQUEST`; invalid body -> `422 VALIDATION_ERROR`; `userId == actorID` or target `role == 'admin'` -> `403 FORBIDDEN`; missing user or missing non-empty `reportId` -> `404 NOT_FOUND`; `user.status == status` -> `409 CONFLICT`. Inside 1 SQL tx (lock order `users -> refresh_tokens`): updates `users.status` + `updated_at`; when transitioning to `suspended`, increments `users.token_version` and calls `RevokeAllUserRefreshTokens`; inserts `admin_audit_logs` (`suspend_user` \| `unsuspend_user`, `target_type='user'`, `target_id=userId`, `report_id`, `reason`). Post-commit on `suspended`: calls `sseRevoker(ctx, userId)` (best-effort). After suspend: existing access JWT -> `403 ACCOUNT_SUSPENDED`, `/auth/login` -> `403 ACCOUNT_SUSPENDED`, `/auth/refresh` -> `401 TOKEN_REUSE_DETECTED` or `403 ACCOUNT_SUSPENDED` (revoked cookie cleared), and even after unsuspend old pre-suspension JWT remains rejected (`401 UNAUTHENTICATED`) due to bumped `token_version`. |
| **R7** | **Immutable Audit Logs & Client Contract (`GET /api/v1/admin/audit-logs`, `make gen`, `@qafia/api-client`)** | `GET /api/v1/admin/audit-logs` accepts `?limit=20` (`1..50`), `?cursor=`, optional `?action=` (enum of 8 DB actions) and `?targetType=` (`poem\|comment\|user\|report`). Invalid filter/limit -> `422 VALIDATION_ERROR`; malformed cursor -> `400 BAD_REQUEST`. Returns newest-first (`created_at DESC, id DESC`) `AdminAuditLogDTO[]` + `platform.PaginationDTO`. No update/delete endpoints exist for `admin_audit_logs`. `make gen` syncs `internal/db`, `openapi.yaml`, and `packages/api-client/src/schema.d.ts`, and `packages/api-client/src/index.ts` exports clean TS aliases for every admin DTO. |

### Non-Goals
- Web Admin UI (`/admin/reports`, nav link) -> `M2-1b`.
- Auto-resolving linked reports when hiding content or suspending users (admin explicitly resolves reports).
- Moderator role, appeals workflow, or TOTP MFA (`docs/DEFERRED.md`).

## 3. Locked API & DTO Contracts

### Routes & Huma `OperationID`s (all under `/api/v1`, Tag: `"Admin"`)

| Method | Path | `OperationID` | Status | Auth + Rate |
| --- | --- | --- | --- | --- |
| `GET` | `/admin/reports` | `admin-list-reports` | `200` | `RequireAdmin` + `RateLimitRead` |
| `POST` | `/admin/reports/{reportId}/resolve` | `admin-resolve-report` | `200` | `RequireAdmin` + `RateLimitSocialWrite` |
| `POST` | `/admin/poems/{poemId}/visibility` | `admin-set-poem-visibility` | `200` | `RequireAdmin` + `RateLimitSocialWrite` |
| `POST` | `/admin/comments/{commentId}/visibility` | `admin-set-comment-visibility` | `200` | `RequireAdmin` + `RateLimitSocialWrite` |
| `POST` | `/admin/users/{userId}/status` | `admin-set-user-status` | `200` | `RequireAdmin` + `RateLimitSocialWrite` |
| `GET` | `/admin/audit-logs` | `admin-list-audit-logs` | `200` | `RequireAdmin` + `RateLimitRead` |

### Request Payloads (exact JSON field names)
- `admin-resolve-report`: `{ "resolution": "resolved" | "dismissed", "reason": string }`
- `admin-set-poem-visibility`: `{ "isHidden": boolean, "reason": string, "reportId"?: string }`
- `admin-set-comment-visibility`: `{ "isHidden": boolean, "reason": string, "reportId"?: string }`
- `admin-set-user-status`: `{ "status": "active" | "suspended", "reason": string, "reportId"?: string }`

### Response DTOs (exact Go struct & JSON field names; list endpoints wrap `{ data, pagination }` using `platform.PaginationDTO`)

| Go Struct (`internal/admin`) | TS Alias (`packages/api-client`) | Exact JSON Fields |
| --- | --- | --- |
| `AdminUserRefDTO` | `AdminUserRef` | `id`, `username`, `displayName`, `role`, `status` |
| `AdminReportPoemTargetDTO` | `AdminReportPoemTarget` | `id`, `title`, `contentExcerpt` (<=240 runes), `language`, `status`, `isHidden`, `author` (`*AdminUserRefDTO`) |
| `AdminReportCommentTargetDTO` | `AdminReportCommentTarget` | `id`, `poemId`, `content`, `isHidden`, `isDeletedAuthor`, `author` (`*AdminUserRefDTO`) |
| `AdminReportUserTargetDTO` | `AdminReportUserTarget` | `id`, `username`, `displayName`, `role`, `status`, `poemsCount` |
| `AdminReportTargetDTO` | `AdminReportTarget` | `exists`, `poem` (`*AdminReportPoemTargetDTO`, omitempty), `comment` (`*AdminReportCommentTargetDTO`, omitempty), `user` (`*AdminReportUserTargetDTO`, omitempty) |
| `AdminReportDTO` | `AdminReport` | `id`, `targetType`, `targetId`, `reason`, `details`, `status`, `resolutionNote`, `createdAt`, `resolvedAt` (`*time.Time`), `reporter` (`*AdminUserRefDTO`), `resolvedBy` (`*AdminUserRefDTO`), `target` (`AdminReportTargetDTO`) |
| `AdminPoemVisibilityDTO` | `AdminPoemVisibility` | `poemId`, `authorId`, `status`, `isHidden`, `authorPoemsCount`, `updatedAt` |
| `AdminCommentVisibilityDTO` | `AdminCommentVisibility` | `commentId`, `poemId`, `authorId` (`*uuid.UUID`), `isHidden`, `updatedAt` |
| `AdminUserStatusDTO` | `AdminUserStatus` | `userId`, `username`, `role`, `status`, `updatedAt` |
| `AdminAuditLogDTO` | `AdminAuditLog` | `id`, `admin` (`*AdminUserRefDTO`), `action`, `targetType`, `targetId`, `reportId` (`*uuid.UUID`), `reason`, `createdAt` |

## 4. Ordered Implementation Plan

1. **SQL Queries (`apps/api/db/queries/admin.sql`):**
   - `ListAdminReportsOpen` (FIFO `created_at ASC, id ASC` with reporter/resolver `LEFT JOIN users`) & `ListAdminReportsClosed` (newest-first `COALESCE(resolved_at, created_at) DESC, id DESC`).
   - `GetAdminReportByID` (single report with reporter/resolver joins for post-resolve response) & `GetReportByIDForUpdate` & `ReportExistsByID`.
   - Batch target-preview queries: `ListAdminPoemTargetsByIDs`, `ListAdminCommentTargetsByIDs`, `ListAdminUserTargetsByIDs` (eliminates N+1 when enriching a page of reports).
   - `ResolveReport` (updates `status`, `resolved_by`, `resolution_note`, `resolved_at`).
   - `SetPoemHidden` (updates `poems.is_hidden`, `updated_at`), `AdjustUserPoemsCountForModeration` (atomic `GREATEST(poems_count + delta, 0)` returning `poems_count`).
   - `GetCommentByIDForUpdate`, `SetCommentHidden`.
   - `GetUserByIDForUpdate`, `SetUserStatus` (updates `status`, `updated_at`, and conditionally bumps `token_version = token_version + 1` when `status = 'suspended'`). Reuse existing `RevokeAllUserRefreshTokens` from `db/queries/auth.sql`.
   - `InsertAdminAuditLog`, `ListAdminAuditLogs` (newest-first `created_at DESC, id DESC` with optional `action`/`target_type` filters and `LEFT JOIN users` for admin ref).
2. **Admin Domain Package (`apps/api/internal/admin/`):**
   - `dto.go`: DTO structs, input structs, strict validators (`reason` 1..500 trimmed runes, enum checks, optional `reportId` UUID check, content excerpt helper).
   - `service.go`: `Service` (`pool`, `queries`, `sseRevoker`, `logger`, `now`), `WithClock`, `WithSSERevoker`, all 6 transactional methods enforcing lock orders, conflict checks, admin protection, and atomic audit log inserts.
   - `handler.go`: `RegisterRoutes(v1, svc, authSvc, limiter)` registering all 6 operations with locked `OperationID`s and `platform.PaginationDTO`.
3. **API Wiring (`apps/api/cmd/api/main.go`):**
   - Instantiate `adminSvc := admin.NewService(pool, queries, logger)`, wire `adminSvc.WithSSERevoker(sseBroker.RevokeUserStream)`, and register `admin.RegisterRoutes(...)` in both `run(...)` and `exportOpenAPI(...)`.
4. **Codegen & TS Client Exports:**
   - Run `make gen` (`sqlc generate` -> `apps/api/internal/db/`, `--export-openapi` -> `apps/api/openapi.yaml`, `openapi-typescript` -> `packages/api-client/src/schema.d.ts`).
   - Add the 10 clean TypeScript DTO aliases listed in §3 to `packages/api-client/src/index.ts`.
5. **Tests (`apps/api/internal/admin/service_test.go`, `integration_test.go`):**
   - Unit tests: validation boundaries (`reason` empty/whitespace/500/501 runes, invalid enums, invalid `reportId`), excerpt truncation (UTF-8 / RTL rune safety).
   - `testcontainers-go` Postgres + Redis integration tests:
     - RBAC matrix across all 6 endpoints (`401` guest, `403 FORBIDDEN` standard user, `403 ACCOUNT_SUSPENDED` suspended user/admin, `200` admin).
     - `GET /admin/reports`: FIFO `open` pagination, newest-first `resolved`/`dismissed` pagination, target preview enrichment for poem/comment/user (including hidden/suspended/deleted targets).
     - `POST /admin/reports/{reportId}/resolve`: resolve + dismiss happy paths, `409` on re-resolve, audit row written.
     - `POST /admin/poems/{poemId}/visibility`: hide/unhide published poem (`users.poems_count` decrements/increments atomically, public `GET /poems/{id}` returns `404` while hidden and `200` after unhide), draft poem hides without changing `poems_count`, `409` on no-op, optional `reportId` linking (`404` on unknown `reportId`).
     - `POST /admin/comments/{commentId}/visibility`: hide/unhide removes/restores comment from `GET /poems/{id}/comments`, leaves `comments_count` unchanged, `409` on no-op.
     - `POST /admin/users/{userId}/status`: self-suspend & admin-target -> `403 FORBIDDEN`; suspend revokes all `refresh_tokens`, bumps `token_version`, invokes `sseRevoker`, blocks active JWT (`403 ACCOUNT_SUSPENDED`), `/auth/login` (`403 ACCOUNT_SUSPENDED`), and `/auth/refresh` (rejected + cookie cleared); unsuspend restores login while pre-suspension JWT remains rejected (`401 UNAUTHENTICATED`).
     - `GET /admin/audit-logs`: newest-first pagination, `?action=` and `?targetType=` filters, verifies all 8 action types recorded with admin ref and reason.
6. **Docs Sync:**
   - Update `specs/codebase-map.md` (add `db/queries/admin.sql` and `internal/admin/` to `apps/api/` entry) and check off `M2-1a` in `specs/roadmap.md` upon completion.

## 5. Verification Checklist

- **Targeted iteration checks:**
  - `go test -race -v ./internal/admin/...`
  - `pnpm --filter web typecheck` (verifies `@qafia/api-client` exports compile cleanly)
- **Final gate command:**
  - `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`)
- **Runtime / MCP smoke check:**
  - Not warranted (pure backend Go API + generated client slice; no web UI routes/forms/auth/media UI changes).
- **Manual checks:**
  - None required beyond `make check` + `testcontainers-go` integration suite.
