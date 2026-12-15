# M1-1a — Auth Core API & Rate Limiter

> Branch: `feat/m1-1a-auth-core`
> Sources of truth: `specs/architecture.md`, `specs/data-model.md`, `specs/api-contract.md` (§1, §3, §11), `specs/roadmap.md`.

## 1. Requirements & Non-Goals

### Requirements

- **R1 — Registration (`POST /api/v1/auth/register` -> `201 Created`)**
  - Rate group: Auth (`10 req / 15 min` per client IP).
  - Input validation (fails with `422 VALIDATION_ERROR` + `fields` map):
    - `email`: valid RFC email format (`net/mail.ParseAddress` with exact addr match, no display name), trimmed & lowercased, `<= 254` chars.
    - `username`: trimmed & lowercased, matches `^[a-z0-9_]{3,30}$`.
    - `displayName`: trimmed, `1–60` runes.
    - `password`: `8–128` bytes (no arbitrary character-class restrictions).
    - `selectedLanguages`: `1–5` unique active codes in `languages`.
    - `primaryLanguage`: active code present in `selectedLanguages`.
    - `ageConfirmed`: must be `true`.
    - `termsAccepted`: must be `true`.
  - Transactionally creates:
    - `users` row (`id` UUIDv7, `role = 'user'`, `status = 'active'`, `email_verified = false`, Argon2id `password_hash`, `age_confirmed_at = NOW()`, `terms_accepted_at = NOW()`, `interface_language = 'en'`, `theme = 'system'`, `token_version = 1`).
    - `notification_preferences` row (`user_id` with default `TRUE` flags).
    - Initial `refresh_tokens` row (new UUIDv7 `family_id`, 32-byte random opaque token stored as SHA-256 hex, `expires_at = NOW() + 7d`, `user_agent`, `ip_address`).
  - Uniqueness conflicts (mapped from Postgres `23505` constraint names):
    - `idx_users_username_unique` -> `409 USERNAME_TAKEN`.
    - `idx_users_email_unique` -> `409 REGISTRATION_CONFLICT` (anti-enumeration; never discloses whether email exists).
  - Invokes optional `VerificationEnqueuer` hook (no-op in M1-1a; wired to `asynq` in M1-1b).
  - **Auto-login response (Decision 1A):** returns `201` with `{ "data": { "accessToken": "<15m-jwt>", "expiresIn": 900, "user": { ... } } }` and sets `qafia_refresh` `HttpOnly` cookie.

- **R2 — Login (`POST /api/v1/auth/login` -> `200 OK`)**
  - Rate group: Auth (`10 req / 15 min` per client IP).
  - Looks up user by trimmed, lowercased `email`.
  - If user does not exist or `password_hash IS NULL` (Google-only account), executes a constant-time dummy Argon2id verification and returns `401 INVALID_CREDENTIALS`.
  - If password verification fails, returns `401 INVALID_CREDENTIALS`.
  - If password matches and `status = 'suspended'`, returns `403 ACCOUNT_SUSPENDED` (checked strictly after password verification to prevent status enumeration).
  - Success: inserts new `refresh_tokens` row (fresh UUIDv7 `family_id`, `7d` TTL), sets `qafia_refresh` cookie (`HttpOnly; SameSite=Lax; Path=/api/v1/auth; Max-Age=604800`, plus `; Secure` iff `COOKIE_SECURE=true`), and returns `200` with `{ "data": { "accessToken", "expiresIn": 900, "user" } }`.

- **R3 — Refresh Rotation & Reuse Detection (`POST /api/v1/auth/refresh` -> `200 OK`)**
  - Auth gate: `Cookie+CSRF`; Rate group: Auth (`10 req / 15 min` per client IP).
  - CSRF/Origin check: requires `X-Requested-With: QafiaWeb` and `Origin` header matching `ALLOWED_ORIGINS` (exact normalized origin match); violation returns `400 BAD_REQUEST`.
  - Missing `qafia_refresh` cookie -> `401 UNAUTHENTICATED`.
  - Transactional rotation (`SELECT ... FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE`):
    - Token hash not found -> clear cookie, return `401 UNAUTHENTICATED`.
    - `used_at IS NOT NULL` or `revoked_at IS NOT NULL` -> execute `UPDATE refresh_tokens SET revoked_at = NOW() WHERE family_id = $1 AND revoked_at IS NULL`, commit revocation, clear cookie, return `401 TOKEN_REUSE_DETECTED`.
    - `expires_at <= NOW()` -> clear cookie, return `401 UNAUTHENTICATED`.
    - Associated user `status = 'suspended'` -> revoke family, commit, clear cookie, return `403 ACCOUNT_SUSPENDED`.
    - Valid token -> set `used_at = NOW()`, insert new `refresh_tokens` row in the same `family_id` with new 7d TTL, commit, set rotated `qafia_refresh` cookie, return `200` with `{ "data": { "accessToken", "expiresIn": 900, "user" } }`.

- **R4 — Logout (`POST /api/v1/auth/logout` -> `204 No Content`)**
  - Auth gate: `Cookie+CSRF`; Rate group: None.
  - Enforces `X-Requested-With: QafiaWeb` + `Origin` allowlist (`400 BAD_REQUEST` on failure).
  - If `qafia_refresh` cookie is present and maps to a stored token, revokes its entire `family_id` (`revoked_at = NOW()`).
  - Always clears `qafia_refresh` cookie (`Max-Age=-1`, matching `Path=/api/v1/auth`, `HttpOnly`, `SameSite=Lax`, `Secure` per config) and returns `204 No Content`.

- **R5 — Current User & Reusable Auth Guards (`GET /api/v1/auth/me` -> `200 OK`)**
  - JWT access token (`HS256`, signed with `JWT_ACCESS_SECRET`, `15m` TTL, claims: `sub` user UUID, `role`, `ver` `token_version`, `iat`, `exp`).
  - Reusable middleware/guards exported from `internal/auth`:
    - `OptionalAuth`: absent `Authorization` header passes anonymously; present invalid/expired/mismatched-version Bearer token returns `401 UNAUTHENTICATED`; suspended user returns `403 ACCOUNT_SUSPENDED`.
    - `RequireAuth`: requires valid Bearer JWT + active DB user with matching `token_version`; attaches `Principal` (`UserID`, `Role`, `EmailVerified`, `TokenVersion`, `PrimaryLanguage`, `SelectedLanguages`) to context.
    - `RequireVerifiedAuth`: enforces `RequireAuth` + `EmailVerified == true` (else `403 EMAIL_NOT_VERIFIED`).
    - `RequireAdmin`: enforces `RequireAuth` + `Role == "admin"` (else `403 FORBIDDEN`).
  - `GET /api/v1/auth/me` uses `RequireAuth` + Feed/Search rate limit (`60 req / 1 min` per User ID) and returns `{ "data": <PrivateUserDTO> }` (`id`, `username`, `displayName`, `email`, `emailVerified`, `role`, `bio`, `location`, `influences`, `theme`, `interfaceLanguage`, `primaryLanguage`, `selectedLanguages`, `followersCount`, `followingCount`, `poemsCount`, `createdAt`) — never `password_hash`.

- **R6 — Redis Sliding-Window Rate Limiter**
  - Atomic Redis Lua script using a sorted set (`ZREMRANGEBYSCORE` + `ZCARD` + `ZADD` + `PEXPIRE`) keyed by `rl:{group}:{subject}`.
  - Configured groups for M1-1a:
    - `auth`: `10` requests per `15m`, keyed by client IP (host stripped from `r.RemoteAddr`, ignoring untrusted `X-Forwarded-For`).
    - `read`: `60` requests per `1m`, keyed by authenticated User ID when present, else client IP (applied to `/auth/me` and `/languages`).
  - Exceeding limit returns `429 RATE_LIMITED` with integer `Retry-After >= 1` header and standard error envelope (`requestId` populated).
  - **Redis outage policy (Decision 2A):**
    - `auth` group: fail-closed (`503 SERVICE_UNAVAILABLE`) + `slog.Warn`.
    - `read` group: fail-open (allow request) + `slog.Warn`.

- **R7 — Security, Contract Sync & Test Gates**
  - Never log passwords, JWTs, refresh tokens, or cookie values.
  - No raw SQL in handlers; handlers bind/validate HTTP inputs and call `auth.Service`.
  - `make gen` regenerates `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts` with zero drift.
  - `make check` passes (`golangci-lint`, `govulncheck`, `go test -race` with real `testcontainers-go` Postgres + Redis, Biome, TS typecheck, Vitest, `pnpm audit`).

### Non-Goals
- Email sending (`asynq` worker), `/auth/verify-email`, `/auth/resend-verification`, `/auth/forgot-password`, `/auth/reset-password`, `/auth/change-password`, `/auth/google`, and `DELETE /users/me` (deferred to **M1-1b**).
- Web `AuthProvider` and auth UI pages (deferred to **M1-1c**).
- Database migrations (all required tables/indexes already exist in `000001_init.up.sql`).

---

## 2. Ordered Implementation Plan

1. **Dependencies (`apps/api/go.mod`, `apps/api/go.sum`) — Approved (Decision 3A)**
   - Add `github.com/golang-jwt/jwt/v5` and promote `golang.org/x/crypto` to a direct dependency (`go get github.com/golang-jwt/jwt/v5` + `go mod tidy` after adding imports).

2. **SQL Queries (`apps/api/db/queries/auth.sql`) & `sqlc` Codegen**
   - Add queries:
     - `CreateUser` (`INSERT INTO users (...) VALUES (...) RETURNING ...`)
     - `CreateDefaultNotificationPreferences` (`INSERT INTO notification_preferences (user_id) VALUES ($1) ON CONFLICT DO NOTHING`)
     - `GetUserByEmail` (`SELECT ... FROM users WHERE email = lower($1)`)
     - `GetUserByID` (`SELECT ... FROM users WHERE id = $1`)
     - `CountActiveLanguagesByCodes` (`SELECT COUNT(*) FROM languages WHERE is_active = TRUE AND code = ANY($1::text[])`)
     - `CreateRefreshToken` (`INSERT INTO refresh_tokens (...) VALUES (...) RETURNING *`)
     - `GetRefreshTokenByHashForUpdate` (`SELECT * FROM refresh_tokens WHERE token_hash = $1 FOR UPDATE`)
     - `MarkRefreshTokenUsed` (`UPDATE refresh_tokens SET used_at = NOW() WHERE id = $1`)
     - `RevokeRefreshTokenFamily` (`UPDATE refresh_tokens SET revoked_at = NOW() WHERE family_id = $1 AND revoked_at IS NULL`)
     - `GetRefreshTokenFamilyByHash` (`SELECT family_id FROM refresh_tokens WHERE token_hash = $1`)

3. **Redis Sliding-Window Rate Limiter (`apps/api/internal/platform/ratelimit.go`, `ratelimit_test.go`)**
   - Implement `RateLimiter` backed by `*redis.Client` + atomic Lua script (`ZREMRANGEBYSCORE`, `ZCARD`, `ZADD`, `PEXPIRE`), `ClientIP(r *http.Request) string`, and `FailMode` (`FailClosed` vs `FailOpen`).
   - Return `(allowed bool, retryAfterSec int, err error)` and provide a reusable Huma/HTTP middleware helper returning `*platform.ErrorResponse` (`429 RATE_LIMITED` with `Retry-After` or `503 SERVICE_UNAVAILABLE`).

4. **Router Composition Hook (`apps/api/internal/platform/server.go`)**
   - Extend `Dependencies` with `RateLimiter *RateLimiter` and `RegisterV1 func(v1 *huma.Group)` so domain modules register onto `/api/v1` without creating circular imports with `internal/platform`.
   - Apply `read` rate limit (`60/1m`) to `GET /api/v1/languages` when `RateLimiter != nil`.
   - Update `ExportOpenAPIYAML(registerV1 ...func(v1 *huma.Group))` so offline OpenAPI export includes all domain routes without needing live DB/Redis.

5. **Auth Cryptography (`apps/api/internal/auth/crypto.go`)**
   - Argon2id (`time=3`, `memory=64*1024`, `threads=2`, `saltLen=16`, `keyLen=32`) with PHC format `$argon2id$v=19$m=65536,t=3,p=2$<b64salt>$<b64hash>` and `subtle.ConstantTimeCompare` verify + precomputed dummy hash for timing-safe failed logins.
   - HS256 JWT (`AccessTokenTTL = 15 * time.Minute`, claims: `sub`, `role`, `ver`, `iat`, `exp`) using `github.com/golang-jwt/jwt/v5` enforcing `jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()})`.
   - Opaque refresh token generator (`32` bytes `crypto/rand`, base64url raw) + `HashToken(raw string) string` (SHA-256 hex).

6. **Auth Middleware & CSRF Guard (`apps/api/internal/auth/middleware.go`)**
   - Define `Principal` struct and context helpers (`WithPrincipal`, `PrincipalFromContext`).
   - Implement Huma middleware/guards: `OptionalAuth`, `RequireAuth`, `RequireVerifiedAuth`, `RequireAdmin`.
   - Implement `ValidateCookieCSRF(r, allowedOrigins)` enforcing `X-Requested-With == "QafiaWeb"` and exact normalized `Origin` match against `ALLOWED_ORIGINS`.

7. **Auth Service (`apps/api/internal/auth/service.go`)**
   - Implement `Service` (takes `*pgxpool.Pool`, `db.Querier`, `JWTSecret`, optional `VerificationEnqueuer`).
   - Implement `Register`, `Login`, `Refresh`, `Logout`, `Me`, and `AuthenticateAccessToken` with strict field validation, Postgres `23505` constraint mapping, and transactional refresh rotation + family reuse revocation.

8. **Auth HTTP Handlers (`apps/api/internal/auth/handler.go`)**
   - Register Huma v2 operations under `/api/v1/auth`:
     - `POST /auth/register` (`201`, Auth IP limiter)
     - `POST /auth/login` (`200`, Auth IP limiter)
     - `POST /auth/refresh` (`200`, CSRF check + Auth IP limiter)
     - `POST /auth/logout` (`204`, CSRF check)
     - `GET /auth/me` (`200`, `RequireAuth` + Read User ID limiter)
   - Implement cookie set/clear helpers (`qafia_refresh`, `Path=/api/v1/auth`, `HttpOnly`, `SameSite=Lax`, `Secure` from `cfg.CookieSecure`).

9. **Server & OpenAPI Wiring (`apps/api/cmd/api/main.go`)**
   - Construct `platform.NewRateLimiter(redisClient, logger)` and `auth.NewService(...)`, pass `RegisterV1` into `platform.NewRouter` and `platform.ExportOpenAPIYAML`.

10. **Codegen & Docs Sync**
    - Run `make gen` (`sqlc generate` -> `--export-openapi` -> `packages/api-client`).
    - Update `specs/codebase-map.md` to add `internal/auth` under Go API & Worker entry files.

11. **Unit & Integration Tests (`apps/api/internal/platform/ratelimit_test.go`, `apps/api/internal/auth/auth_test.go`)**
    - Full unit + `testcontainers-go` Postgres 16 + Redis 7 suite (see Verification Checklist).

---

## 3. Verification Checklist

### Unit Tests
- [ ] Argon2id hash/verify succeeds for valid password, rejects wrong password and malformed PHC strings, uses unique random salts.
- [ ] JWT sign/parse round-trips `sub`, `role`, `ver`, rejects expired tokens, wrong secret, and non-HS256 algorithms (`none`, `RS256`).
- [ ] Input validation tests cover invalid email, bad username regex, short/long password (`7` and `129` bytes), `primaryLanguage` missing from `selectedLanguages`, `ageConfirmed=false`, `termsAccepted=false` -> `422 VALIDATION_ERROR` with exact `fields` keys.
- [ ] `ValidateCookieCSRF` rejects missing `X-Requested-With`, wrong `X-Requested-With`, missing `Origin`, and disallowed `Origin` (`400 BAD_REQUEST`).

### Integration Tests (`testcontainers-go` Postgres 16 + Redis 7)
- [ ] **Register happy path & anti-enumeration:** `POST /auth/register` returns `201`, sets `qafia_refresh` cookie (`HttpOnly`, `SameSite=Lax`, `Path=/api/v1/auth`), creates `notification_preferences`, never returns `password_hash`; duplicate username -> `409 USERNAME_TAKEN`; duplicate email (including mixed-case) -> `409 REGISTRATION_CONFLICT`.
- [ ] **Login & suspension:** valid login returns `200` + JWT + cookie; unknown email, wrong password, and Google-only user (`password_hash IS NULL`) all return `401 INVALID_CREDENTIALS`; suspended user with valid password returns `403 ACCOUNT_SUSPENDED` (and wrong password still returns `401 INVALID_CREDENTIALS`).
- [ ] **Refresh rotation & family reuse detection:**
  1. Login produces refresh token `T1`.
  2. `POST /auth/refresh` with `T1` + valid CSRF/Origin returns `200`, new JWT, and rotated cookie `T2`.
  3. Replaying already-used `T1` returns `401 TOKEN_REUSE_DETECTED` and revokes the entire `family_id`.
  4. Subsequent `POST /auth/refresh` with `T2` (same family) fails with `401 TOKEN_REUSE_DETECTED` (family permanently revoked).
  5. Expired refresh token returns `401 UNAUTHENTICATED`.
- [ ] **Logout:** `POST /auth/logout` with valid CSRF/Origin returns `204`, clears cookie (`Max-Age=-1`), and revokes family so reusing the old cookie on `/auth/refresh` fails.
- [ ] **`GET /auth/me` & auth guards / IDOR:**
  - Missing/invalid Bearer token -> `401 UNAUTHENTICATED`.
  - Valid JWT returns `200` private user DTO without `password_hash`.
  - Incrementing `users.token_version` in DB immediately invalidates active JWT -> `401 UNAUTHENTICATED`.
  - Suspending user immediately causes `GET /auth/me` -> `403 ACCOUNT_SUSPENDED`.
  - Test route guarded by `RequireVerifiedAuth` rejects unverified user (`403 EMAIL_NOT_VERIFIED`) and allows verified user (`200`).
  - Test route guarded by `RequireAdmin` rejects `role='user'` (`403 FORBIDDEN`) and allows `role='admin'` (`200`).
- [ ] **Redis sliding-window rate limiter:**
  - 10 requests to `/auth/login` from same IP succeed/process normally; 11th returns `429 RATE_LIMITED` with `Retry-After >= 1` and standard error envelope containing `requestId`.
  - Simulated Redis failure returns `503 SERVICE_UNAVAILABLE` on Auth route (fail-closed) and `200` on `/languages` (fail-open).

### Build, Codegen & CI Verification
- [ ] `make gen` completes cleanly and `apps/api/openapi.yaml` + `packages/api-client/src/schema.d.ts` include `/api/v1/auth/register`, `/login`, `/refresh`, `/logout`, `/me`.
- [ ] `make check` passes completely (`golangci-lint`, `govulncheck`, `go test -race ./...`, `biome check`, `typecheck`, `vitest`, `pnpm audit`) with real output reported.
