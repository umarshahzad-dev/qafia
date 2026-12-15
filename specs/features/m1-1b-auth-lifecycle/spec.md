# M1-1b — Auth Verification, Recovery, Google OAuth & Hybrid Delete API

- **Branch:** `feat/m1-1b-auth-lifecycle`
- **Decisions Locked:** `1A` (single slice + approve `github.com/hibiken/asynq` & `google.golang.org/api`), `2A` (`change-password` bumps `token_version` & returns fresh `SessionDTO`), `3A` (`400 BAD_REQUEST` for invalid/expired one-time tokens).

---

## 1. Requirements & Non-Goals

| ID | Requirement & Measurable Pass/Fail Criteria |
| --- | --- |
| **R1** | **`asynq` Queue & Worker (`cmd/worker`, `internal/platform/tasks.go`):** `platform.LoadWorkerConfig(getenv)` validates worker-scoped env vars (`APP_ENV`, `APP_BASE_URL`, `DATABASE_URL`, `REDIS_URL`, `S3_*`, `MAIL_PROVIDER` + `SMTP_ADDR`/`RESEND_API_KEY`, `MAIL_FROM`) without requiring `API_PORT`, `JWT_ACCESS_SECRET`, or `COOKIE_SECURE` (zero `docker-compose.yml` changes). `TaskEnqueuer` / `AsynqEnqueuer` enqueues `email:send_verification`, `email:send_password_reset`, and `media:delete_keys` with `MaxRetry(3)` and `Timeout(30s)`. `cmd/worker` runs `asynq.Server` wired to `EmailSender` (Mailpit SMTP / Resend) and `S3Client`, builds `${APP_BASE_URL}/verify-email?token=...` and `${APP_BASE_URL}/reset-password?token=...` (URL-escaped), deletes each S3 key on `media:delete_keys` (returning joined errors for retry), shuts down gracefully on `SIGINT`/`SIGTERM`, and never logs raw tokens or URLs. |
| **R2** | **Email Verification (`Register` hook, `POST /auth/verify-email`, `POST /auth/resend-verification`):** `Register` creates a 32-byte CSPRNG `email_verify` token (24h TTL, SHA-256 hex in `auth_tokens`) inside the registration tx and enqueues `email:send_verification` post-commit (log warning on enqueue failure; do not fail `201`). `POST /api/v1/auth/verify-email` (`Public`, 10/15m IP) accepts `{ "token" }`; returns `400 BAD_REQUEST` if missing, unknown, consumed, or expired; otherwise atomically consumes all active `email_verify` tokens for the user, sets `email_verified = TRUE`, and returns `200` `{ "data": { "verified": true } }`. `POST /api/v1/auth/resend-verification` (`Auth`, 10/15m IP) returns `200` `{ "data": { "sent": false, "alreadyVerified": true } }` no-op if already verified; otherwise invalidates prior active `email_verify` tokens, inserts a fresh 24h token, enqueues `email:send_verification` (`503 SERVICE_UNAVAILABLE` if enqueuer unavailable/fails), and returns `200` `{ "data": { "sent": true, "alreadyVerified": false } }`. |
| **R3** | **Password Recovery (`POST /auth/forgot-password`, `POST /auth/reset-password`):** `POST /api/v1/auth/forgot-password` (`Public`, 10/15m IP) validates email format (`422 VALIDATION_ERROR` if invalid) and always returns identical `200 OK` `{ "data": { "message": "If an account exists for that email, a password reset link has been sent." } }` (zero enumeration). Only if an `active` user matches `lower(email)`, invalidates prior active `password_reset` tokens, inserts a 30m SHA-256-hashed token, and enqueues `email:send_password_reset`. `POST /api/v1/auth/reset-password` (`Public`, 10/15m IP) accepts `{ "token", "newPassword" }`; validates `newPassword` 8–128 bytes (`422 VALIDATION_ERROR`) and non-empty `token` (`400 BAD_REQUEST`); locks token `FOR UPDATE` (`400 BAD_REQUEST` if missing/consumed/expired; `403 ACCOUNT_SUSPENDED` if user suspended); consumes all active `password_reset` tokens, updates Argon2id `password_hash`, increments `token_version`, revokes all user `refresh_tokens`, and returns `200` `{ "data": { "reset": true } }`. |
| **R4** | **Change Password (`POST /auth/change-password`):** `Auth` + optional `qafia_refresh` cookie extraction + 10/15m IP limit. Accepts `{ "currentPassword", "newPassword" }`; validates `newPassword` 8–128 bytes (`422 VALIDATION_ERROR`); rejects empty `currentPassword`, Google-only (`password_hash IS NULL`), or mismatched password with `401 INVALID_CREDENTIALS` (running dummy Argon2id check when `password_hash IS NULL`). In one tx: updates Argon2id `password_hash`, increments `token_version`, and revokes all active `refresh_tokens` for the user **except** the family matching the caller's valid `qafia_refresh` cookie (if present and owned by user; else revokes all). Returns `200 OK` `{ "data": SessionDTO }` containing a freshly signed 15m `accessToken` with the bumped `token_version` (does not overwrite `qafia_refresh`). |
| **R5** | **Google OAuth (`POST /auth/google`):** `Public` + 10/15m IP limit. Verifies `idToken` against `GOOGLE_CLIENT_ID` via injectable `GoogleTokenVerifier` (`503 SERVICE_UNAVAILABLE` if `GOOGLE_CLIENT_ID` empty or verifier nil; `401 UNAUTHENTICATED` if invalid/expired/missing `sub` or `email`). Resolution order: (1) existing `google_sub` -> `403 ACCOUNT_SUSPENDED` if suspended, else `200` `SessionOutput` + `qafia_refresh` cookie; (2) matching `lower(email)` -> link `google_sub` **only** if both Google `email_verified` and Qafia `email_verified` are `true` (reject suspended with `403 ACCOUNT_SUSPENDED`), else `409 EMAIL_EXISTS_UNVERIFIED`; (3) new user -> require Google `email_verified = true` (else `403 EMAIL_NOT_VERIFIED`); if any of `username`, `ageConfirmed=true`, `termsAccepted=true`, `primaryLanguage`, `selectedLanguages` is missing -> `422 ONBOARDING_REQUIRED`; validate fields & active `languages` (`422 VALIDATION_ERROR`), clamp Google `name` (fallback `username`) to 1–60 runes, create user (`password_hash = NULL`, `email_verified = TRUE`) + `notification_preferences` + refresh token family (`409 USERNAME_TAKEN` on username collision), return `200` `SessionOutput` + `qafia_refresh` cookie. |
| **R6** | **Step-Up Hybrid Account Deletion (`DELETE /users/me`):** `Auth` + 10/15m IP limit. Accepts JSON `{ "password"?, "googleIdToken"? }`. Step-up check: accepts valid Argon2id `password` (when `password_hash` set) OR valid `googleIdToken` matching `user.google_sub` with `iat` within `[now-10m, now+1m]` (when `google_sub` set); rejects missing/wrong/stale credentials with `401 INVALID_CREDENTIALS`. In one SQL tx: (1) collect `storage_key`s from `media_assets WHERE owner_id = $userId`; (2) decrement affected other users' `followers_count` (outgoing follows) & `following_count` (incoming follows), other users' poems' `likes_count` & `reposts_count`, and other users' poems' comments' `likes_count`; (3) for comments authored by `$userId` on other users' poems: delete replies (`parent_id IS NOT NULL`) first and decrement parent `replies_count` & poem `comments_count`; then anonymize top-level comments with `replies_count > 0` (`author_id = NULL, is_deleted_author = TRUE, content = '[deleted]'`) and delete leaf top-level comments (`replies_count = 0`) decrementing poem `comments_count`; (4) `DELETE FROM users WHERE id = $userId` (cascading owned rows; `ON DELETE SET NULL` preserving anonymized `reports` and `admin_audit_logs`). Post-commit: enqueue `media:delete_keys` if `len(storageKeys) > 0` (warn on enqueue failure). Returns `204 No Content` with `Set-Cookie` clearing `qafia_refresh` (`Max-Age=-1`). |
| **R7** | **Contract & Verification Gates:** `make gen` regenerates `apps/api/internal/db/*`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts` with zero diff drift; `make check` passes completely (`golangci-lint`, `govulncheck`, `go test -race ./...` incl. `testcontainers-go` Postgres + Redis, Biome, Web typecheck, Web tests, `pnpm audit`). |

### Non-Goals
- No `apps/web` UI or `AuthProvider` (`M1-1c`).
- No presigned media upload endpoints or daily orphan media cleanup cron (`M1-2a`).
- No new SQL migrations (all tables/columns/indexes exist in `000001_init.up.sql`).
- No SSE disconnect broadcast on account deletion (`M1-7a`).
- No `docker-compose.yml` or `Makefile` edits.

---

## 2. Ordered Implementation Plan

1. **Dependencies (`apps/api/go.mod`):**
   - Run `go get github.com/hibiken/asynq google.golang.org/api/idtoken` inside `apps/api` and tidy.
2. **Worker Config & `asynq` Tasks (`apps/api/internal/platform/config.go`, `apps/api/internal/platform/tasks.go`):**
   - Add `LoadWorkerConfig(getenv)` + `ValidateWorker()` in [config.go](file:///d:/Code/Projects/Qafia/apps/api/internal/platform/config.go).
   - Create `apps/api/internal/platform/tasks.go`: task types (`email:send_verification`, `email:send_password_reset`, `media:delete_keys`), JSON payloads, `TaskEnqueuer` interface, `AsynqEnqueuer` (`NewAsynqEnqueuer(redisURL)`, `Close()`), and `NewWorkerMux(appBaseURL, mailer, s3, logger)` with text+HTML email templates and S3 key deletion handler.
3. **SQL Queries (`apps/api/db/queries/auth.sql`) & `sqlc` Gen:**
   - Add queries for:
     - `auth_tokens`: `CreateAuthToken`, `ConsumeActiveAuthTokensByUserPurpose`, `GetAuthTokenByHashForUpdate`.
     - User auth updates: `MarkUserEmailVerified`, `UpdateUserPasswordAndBumpTokenVersion`, `RevokeAllUserRefreshTokens`, `RevokeOtherUserRefreshTokens`, `GetUserByGoogleSub`, `LinkUserGoogleSub`, `CreateGoogleUser`.
     - Hybrid Delete: `ListUserMediaStorageKeys`, `DecrementFollowersCountForDeletedUser`, `DecrementFollowingCountForDeletedUser`, `DecrementPoemLikesCountForDeletedUser`, `DecrementCommentLikesCountForDeletedUser`, `DecrementPoemRepostsCountForDeletedUser`, `DeleteUserRepliesOnOtherPoemsAndUpdateCounts` (CTE deleting replies + updating parent `replies_count` & poem `comments_count`), `AnonymizeUserParentCommentsOnOtherPoems`, `DeleteUserLeafCommentsOnOtherPoemsAndUpdateCounts`, `DeleteUserByID`.
4. **Google ID Token Verifier (`apps/api/internal/auth/google.go`):**
   - Define `GoogleClaims`, `GoogleTokenVerifier` interface, and `IDTokenVerifier` using `google.golang.org/api/idtoken.Validate` (parsing `sub`, `email`, `email_verified`, `name`, `iat`).
5. **Auth Service Extensions (`apps/api/internal/auth/service.go`):**
   - Replace `VerificationEnqueuer` with `platform.TaskEnqueuer` and add `GoogleTokenVerifier` + `googleClientID` dependencies (`NewService` or option/setter).
   - Update `Register` to persist the 24h `email_verify` token in `auth_tokens` and enqueue `email:send_verification`.
   - Implement `VerifyEmail`, `ResendVerification`, `ForgotPassword`, `ResetPassword`, `ChangePassword`, `GoogleAuth`, and `DeleteMe`.
6. **HTTP Routes (`apps/api/internal/auth/handler.go`):**
   - Register on `/api/v1/auth`: `POST /verify-email`, `POST /resend-verification`, `POST /forgot-password`, `POST /reset-password`, `POST /change-password`, `POST /google`.
   - Register on `/api/v1`: `DELETE /users/me` (`RequireAuth`, Auth IP rate limit, `204 No Content` + clear `qafia_refresh` cookie).
7. **Process Wiring (`apps/api/cmd/api/main.go`, `apps/api/cmd/worker/main.go`):**
   - Wire `platform.NewAsynqEnqueuer(cfg.RedisURL)` (closed on shutdown) and `auth.NewIDTokenVerifier()` into `auth.NewService` in [cmd/api/main.go](file:///d:/Code/Projects/Qafia/apps/api/cmd/api/main.go).
   - Replace stub in [cmd/worker/main.go](file:///d:/Code/Projects/Qafia/apps/api/cmd/worker/main.go) with `LoadWorkerConfig` -> `NewEmailSender` + `NewS3Client` -> `asynq.NewServer` + `NewWorkerMux` + graceful signal shutdown.
8. **Codegen (`make gen`):**
   - Regenerate `apps/api/internal/db/*`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
9. **Tests (`apps/api/internal/platform/tasks_test.go`, `apps/api/internal/auth/auth_test.go`, `apps/api/internal/platform/config_test.go`):**
   - Add comprehensive unit + `testcontainers-go` integration tests per Section 3 below.
10. **Docs Sync:**
    - No new top-level modules or folders added; `specs/codebase-map.md`, `specs/architecture.md`, and `specs/ui-ux.md` require no updates.

---

## 3. Verification Checklist

### Unit & Integration Tests (`testcontainers-go` Postgres 16 + Redis 7)
- [ ] **Worker Config (`config_test.go`):** `LoadWorkerConfig` succeeds with only worker-scoped env vars (no `API_PORT` / `JWT_ACCESS_SECRET` / `COOKIE_SECURE`) and fails fast on missing `REDIS_URL`, `DATABASE_URL`, or invalid `MAIL_PROVIDER`.
- [ ] **Worker Tasks (`tasks_test.go`):**
  - `email:send_verification` & `email:send_password_reset` handlers render properly escaped links targeting `APP_BASE_URL` and deliver via fake `EmailSender`; fail & retry on sender error; never emit raw token into captured `slog` output.
  - `media:delete_keys` deletes all keys via fake `S3Client` and returns error if any key deletion fails.
  - `AsynqEnqueuer` enqueues tasks into live Redis container (`testcontainers-go` Redis) and task inspection verifies queue entry + `MaxRetry(3)`.
- [ ] **Email Verification (`auth_test.go`):**
  - `Register` inserts SHA-256 `email_verify` token in `auth_tokens` and enqueues verification email with raw token.
  - `POST /auth/verify-email` verifies user (`email_verified = true`), rejects second use (`400`), rejects expired (>24h via clock override, `400`), and rejects unknown token (`400`).
  - `POST /auth/resend-verification` invalidates previous active token (old token returns `400`), issues working new token, and returns `alreadyVerified: true` no-op once verified.
- [ ] **Password Recovery & Change (`auth_test.go`):**
  - `POST /auth/forgot-password` returns identical `200` for existing active user, suspended user, and unknown email; only active user receives enqueued reset token.
  - `POST /auth/reset-password` consumes 30m token, rejects expired/reused token (`400`), rejects short password (`422`), rejects suspended user (`403`), updates Argon2id password, bumps `token_version` (old access JWT -> `401`), revokes all refresh tokens, and allows login with new password.
  - `POST /auth/change-password` rejects wrong password or Google-only user (`401`), bumps `token_version` (old access JWT -> `401`), revokes **other** session families while preserving caller's `qafia_refresh` family, and returns working fresh `accessToken`.
- [ ] **Google OAuth (`auth_test.go`):**
  - Unconfigured `GOOGLE_CLIENT_ID` -> `503`; invalid ID token -> `401`.
  - First-time Google signup without onboarding fields -> `422 ONBOARDING_REQUIRED`; with valid onboarding -> `200` `SessionDTO` + `qafia_refresh` cookie (`password_hash IS NULL`, `email_verified = true`); duplicate username -> `409 USERNAME_TAKEN`.
  - Existing `google_sub` -> `200` sign-in (`403 ACCOUNT_SUSPENDED` if suspended).
  - Dual-verified E1 matrix: matching email with Google `verified=true` + Qafia `verified=true` -> links `google_sub` & signs in (`200`); Qafia `verified=false` -> `409 EMAIL_EXISTS_UNVERIFIED`; Google `verified=false` -> `409 EMAIL_EXISTS_UNVERIFIED`.
- [ ] **Step-Up Hybrid Delete (`auth_test.go`):**
  - Rejects missing/wrong password (`401`), stale (>10m `iat`) or mismatched-`sub` `googleIdToken` (`401`).
  - Password account & Google-only account both succeed with valid step-up -> `204` + clears `qafia_refresh` cookie; subsequent `/auth/me` returns `401`.
  - Counter & Hybrid Comment invariants verified in Postgres:
    - Outgoing & incoming follows decrement other users' `followers_count` & `following_count`.
    - Likes & reposts on other users' poems/comments decrement `likes_count` & `reposts_count`.
    - Reply by deleting user on another user's poem is deleted and decrements parent `replies_count` + poem `comments_count`.
    - Top-level comment by deleting user with replies from another user is anonymized (`author_id = NULL, is_deleted_author = TRUE, content = '[deleted]'`) preserving thread; top-level comment whose ONLY reply was by the deleting user is hard-deleted after the reply is removed.
    - `reports` & `admin_audit_logs` rows remain with `reporter_id`/`admin_id = NULL`.
    - Collected `media_assets.storage_key`s are enqueued on `media:delete_keys`.
- [ ] **Rate Limits & Codegen:** Auth IP rate limit (`429` + `Retry-After`) enforced on new endpoints; `make gen` produces clean OpenAPI + TS client; `make check` passes with zero errors.

### Manual Smoke Check (Optional, Local Docker Compose)
- [ ] `make up`, register a user, confirm verification email arrives in Mailpit (`http://localhost:8025`), click/submit token to `/api/v1/auth/verify-email`, verify `emailVerified: true` on `/api/v1/auth/me`.
