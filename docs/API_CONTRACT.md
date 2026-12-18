# Qafia — HTTP & SSE API Contract (v1)

> Authoritative contract for `apps/api` (Go `chi` + `huma/v2`). Huma exports OpenAPI 3.1 directly from Go structs; `make gen` generates `packages/api-client` for `apps/web`. Zero TBDs.

## 1. Conventions, Envelopes & Status Codes

- **Base Path:** `/api/v1` (local: `http://localhost:8080/api/v1`; health/metrics at root: `/healthz`, `/readyz`, `/metrics`).
- **Content Type:** `application/json; charset=utf-8` (except `GET /api/v1/events/stream` which is `text/event-stream`).
- **Request Body Cap:** `1 MB` max on all JSON routes.
- **Request Tracing:** Server accepts or generates `X-Request-ID` (UUIDv7) and returns it in every response header and error body.
- **ID & Path Parameter Convention:** UUIDv7 strings everywhere (`0194f2a8-...`). Public profile reads use `{username}` (human-readable shareable URLs); all user mutations (`follow`, `block`, `admin/status`) use immutable `{userId}` so username changes never break in-flight requests.
- **Pagination:** Cursor-based on all lists. Query params: `?limit=20&cursor=<opaque_base64url>`. Default `limit = 20`, hard max `limit = 50` (values `> 50` return `422 VALIDATION_ERROR`).
- **Custom Huma Error Format:** Huma's error constructor is overridden to always emit the Error Envelope below (never raw RFC 9457).

### Standard Success Envelopes

```json
{
  "data": { "id": "0194f2a8-1b2c-7d3e-8f4a-5b6c7d8e9f01" }
}
```

```json
{
  "data": [],
  "pagination": {
    "nextCursor": "eyJhbmNob3IiOiIyMDI2LTEyLTE0VDE5OjAwOjAwWiIsInBoYXNlIjoiaG90Iiwic2NvcmUiOjEyLjQsImlkIjoiMDE5NGYyYTgifQ",
    "hasMore": true
  }
}
```

### Standard Error Envelope

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "One or more fields are invalid.",
    "fields": {
      "title": ["Must be between 1 and 120 characters."]
    },
    "requestId": "0194f2a8-9999-7000-8000-000000000001"
  }
}
```

### HTTP Status Code Rules

| Status | Exact Usage |
| --- | --- |
| `200 OK` | Standard read, update, cached AI hit, or idempotent social action returning updated state |
| `201 Created` | Resource created synchronously (`POST /poems`, `POST /collections`, etc.) |
| `202 Accepted` | Async job accepted into `asynq` (`POST /poems/{id}/ai-analysis`, `POST /ai/generate`) |
| `204 No Content` | Permanent deletion (`DELETE /poems/{id}`, `DELETE /users/me`, `POST /auth/logout`) |
| `400 Bad Request` | Malformed JSON, missing required CSRF/Origin header, invalid UUID or cursor syntax |
| `401 Unauthorized` | Missing, expired, invalid, or reused token; invalid login credentials |
| `403 Forbidden` | Authenticated user lacks role, ownership, verified email, or is blocked/suspended |
| `404 Not Found` | Resource does not exist, is hidden by moderation, or is hidden by a bidirectional block |
| `409 Conflict` | Uniqueness or state-transition conflict (username taken, OAuth unverified email, active AI job) |
| `422 Unprocessable Entity` | Valid JSON that fails field/domain validation rules (includes `fields` map) |
| `429 Too Many Requests` | Rate limit or daily AI quota exceeded (always includes `Retry-After` header in seconds) |
| `500 Internal Server Error` | Unhandled server failure (generic message only; stack traces never exposed) |
| `503 Service Unavailable` | Readiness failure (DB or Redis unreachable) |

### Auth Gate Legend

- `Public`: No token required.
- `OptionalAuth`: Works for guests; when `Authorization: Bearer <accessToken>` is present, adds viewer context (`isLiked`, `isFollowing`, `isReposted`, bidirectional `blocks` filtering, language weights).
- `Auth`: Valid access JWT required (`email_verified` may be `false`).
- `VerifiedAuth`: Valid access JWT **and** `email_verified = true` required (otherwise `403 EMAIL_NOT_VERIFIED`).
- `Cookie+CSRF`: Valid `HttpOnly` refresh cookie + header `X-Requested-With: QafiaWeb` + `Origin` allowlist match.
- `Admin`: Valid access JWT with `role = admin`.

## 2. Ops & Metadata Endpoints

| Method | Path | Auth | Rate Group | Purpose |
| --- | --- | --- | --- | --- |
| `GET` | `/healthz` | `Public` | None | Liveness probe (`200 {"status":"ok"}`) |
| `GET` | `/readyz` | `Public` | None | Readiness probe (pings Postgres + Redis; `200` or `503`) |
| `GET` | `/metrics` | Internal/Admin | None | Prometheus metrics scrape endpoint |
| `GET` | `/api/v1/languages` | `Public` | Feed/Search | List active supported languages (`en`, `ur`, `tr`, `bn`, `ar`) |

## 3. Authentication Endpoints (`/api/v1/auth`)

| Method | Path | Auth | Rate Group | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/auth/register` | `Public` | Auth (10/15m IP) | `201` | Register email/password account + send verification email |
| `POST` | `/auth/login` | `Public` | Auth (10/15m IP) | `200` | Authenticate, return access JWT + set `HttpOnly` refresh cookie |
| `POST` | `/auth/google` | `Public` | Auth (10/15m IP) | `200` | Verify Google ID token, sign in or link (dual-verified E1 rule) |
| `POST` | `/auth/refresh` | `Cookie+CSRF` | Auth (10/15m IP) | `200` | Rotate refresh token family, issue new access JWT + cookie |
| `POST` | `/auth/logout` | `Cookie+CSRF` | None | `204` | Revoke current refresh token family + clear cookie |
| `GET` | `/auth/me` | `Auth` | Feed/Search | `200` | Return authenticated user private profile + preferences |
| `POST` | `/auth/verify-email` | `Public` | Auth (10/15m IP) | `200` | Consume 24h verification token, set `email_verified = true` |
| `POST` | `/auth/resend-verification` | `Auth` | Auth (10/15m IP) | `200` | Re-issue 24h verification email (no-op if already verified) |
| `POST` | `/auth/forgot-password` | `Public` | Auth (10/15m IP) | `200` | Enqueue 30m reset email (always returns generic `200 OK`) |
| `POST` | `/auth/reset-password` | `Public` | Auth (10/15m IP) | `200` | Consume reset token, update Argon2id hash, revoke all sessions |
| `POST` | `/auth/change-password` | `Auth` | Auth (10/15m IP) | `200` | Verify `currentPassword`, set `newPassword`, revoke other sessions |

### Key Auth Payloads

```json
// POST /api/v1/auth/register
{
  "email": "poet@example.com",
  "username": "mir_taqi",
  "displayName": "Mir Taqi",
  "password": "my-secret-passphrase",
  "primaryLanguage": "ur",
  "selectedLanguages": ["ur", "en"],
  "ageConfirmed": true,
  "termsAccepted": true
}
```

```json
// POST /api/v1/auth/login -> 200 OK (+ Set-Cookie: qafia_refresh=...; HttpOnly; Secure; SameSite=Lax; Path=/api/v1/auth)
{
  "data": {
    "accessToken": "<15m-jwt>",
    "expiresIn": 900,
    "user": {
      "id": "0194f2a8-...",
      "username": "mir_taqi",
      "displayName": "Mir Taqi",
      "email": "poet@example.com",
      "emailVerified": false,
      "role": "user",
      "theme": "system",
      "interfaceLanguage": "en",
      "primaryLanguage": "ur",
      "selectedLanguages": ["ur", "en"]
    }
  }
}
```

- **Google OAuth (`POST /auth/google`):** Accepts `{ "idToken": "<google_id_token>", "username": "mir_taqi", "ageConfirmed": true, "termsAccepted": true, "primaryLanguage": "en", "selectedLanguages": ["en"] }`. For existing linked accounts, only `idToken` is required. For first-time Google signups, if `username`, consent flags, or language preferences are omitted, returns `422 ONBOARDING_REQUIRED` so the frontend renders the 1-step onboarding form. If the Google email matches an existing password account, auto-links **only** when both Google `email_verified: true` and Qafia `email_verified: true`; otherwise rejects with `409 EMAIL_EXISTS_UNVERIFIED`.
- **Anti-Enumeration:** `/auth/login` always returns `401 INVALID_CREDENTIALS`. `/auth/register` returns `409 USERNAME_TAKEN` on username collision and generic `409 REGISTRATION_CONFLICT` on email collision.

## 4. Users & Media Endpoints (`/api/v1/users`, `/api/v1/media`)

| Method | Path | Auth | Ownership / Rule | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/users/{username}` | `OptionalAuth` | Public unless blocked/suspended (`404`) | `200` | Public profile (never returns `email` or `password_hash`) |
| `PATCH` | `/users/me` | `Auth` | Self | `200` | Update `displayName`, `bio`, `location`, `influences`, `theme` |
| `PATCH` | `/users/me/username` | `Auth` | Self | `200` | Change unique lowercase username (`^[a-z0-9_]{3,30}$`) |
| `PUT` | `/users/me/languages` | `Auth` | Self | `200` | Update `interfaceLanguage`, `primaryLanguage`, `selectedLanguages` |
| `DELETE` | `/users/me` | `Auth` | Self + step-up auth | `204` | Hybrid account deletion (requires `password` or fresh `googleIdToken`) |
| `GET` | `/users/{username}/poems` | `OptionalAuth` | Published only (unless blocked -> `404`) | `200` | Paginated published poems (`?language=&limit=&cursor=`) |
| `GET` | `/users/{username}/followers` | `OptionalAuth` | Excludes blocked accounts | `200` | Paginated follower summaries |
| `GET` | `/users/{username}/following` | `OptionalAuth` | Excludes blocked accounts | `200` | Paginated following summaries |
| `POST` | `/media/presign` | `Auth` | Self | `201` | Authorize S3 direct upload (`purpose`, `contentType`, `sizeBytes`) |
| `POST` | `/media/{mediaId}/confirm` | `Auth` | Owner of `mediaId` | `200` | Verify S3 magic bytes, activate asset, bind to profile avatar/cover |

```json
// DELETE /api/v1/users/me (step-up verification mandatory)
{
  "password": "current-password-or-omit-if-google",
  "googleIdToken": "fresh-token-if-google-only-account"
}
```

```json
// POST /api/v1/media/presign -> 201 Created
{
  "data": {
    "mediaId": "0194f2a8-...",
    "uploadUrl": "[https://s3.example.com/qafia-media/](https://s3.example.com/qafia-media/)...",
    "method": "PUT",
    "headers": { "Content-Type": "image/webp" },
    "expiresIn": 300
  }
}
```

## 5. Poetry & Deterministic Prosody Endpoints (`/api/v1/poems`)

| Method | Path | Auth | Ownership / Rule | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/poems/detect-language` | `Auth` | Self | `200` | Run deterministic Unicode-script detector on draft text (`< 5ms`) |
| `POST` | `/poems/preview-prosody` | `Auth` | Self (read-limited, zero DB writes) | `200` | Run deterministic prosody analysis on draft text (`en`, `ur`, `tr`, `bn`, `ar`, or auto-detect) |
| `POST` | `/poems` | `Auth` (`VerifiedAuth` if `publish=true`) | Self (`authorId` server-set) | `201` | Create `DRAFT` (or publish immediately if `publish: true`) |
| `GET` | `/poems/mine` | `Auth` | Self | `200` | List own poems by `?status=draft\|published\|archived` |
| `GET` | `/poems/{poemId}` | `OptionalAuth` | `DRAFT`/`ARCHIVED`: owner only (`404` to others); `PUBLISHED`: public unless blocked/hidden | `200` | Get poem + author + `prosodyResult` + latest `aiAnalysis` (if any) |
| `PATCH` | `/poems/{poemId}` | `Auth` | Owner | `200` | Update title, content, language, secondaryLanguages, hashtags; re-runs prosody & marks AI analysis `isStale = true` if published |
| `POST` | `/poems/{poemId}/publish` | `VerifiedAuth` | Owner | `200` | Transition `DRAFT/ARCHIVED -> PUBLISHED`, run prosody, auto-add language to `selectedLanguages` if missing |
| `POST` | `/poems/{poemId}/unpublish` | `Auth` | Owner | `200` | Transition `PUBLISHED -> DRAFT` |
| `POST` | `/poems/{poemId}/archive` | `Auth` | Owner | `200` | Transition `PUBLISHED -> ARCHIVED` |
| `DELETE` | `/poems/{poemId}` | `Auth` | Owner | `204` | Hard-delete poem and cascade engagement/collections |

```json
// POST /api/v1/poems -> 201 Created
{
  "title": "Evening in Konya",
  "content": "Line one...\nLine two...\n\nStanza two...",
  "language": "tr",
  "secondaryLanguages": ["en"],
  "hashtags": ["aksam", "siir"],
  "publish": true
}
```

```json
// Prosody object returned inside PoemDTO (computed synchronously in internal/prosody)
// Optional fields: formHint, radif, qafiaStems, isMatla (ur/ar), rawi (ar), redif, uyakStems (tr),
// meter.pattern, meter.caesura, meter.syllablesPerLine.
// meter.system values: syllable_rhyme (en), radif_qafia (ur), hece (tr), matra (bn), qafiya_rawi (ar).
{
  "prosodyResult": {
    "language": "ur",
    "lineCount": 6,
    "stanzaCount": 3,
    "rhymeScheme": "AA BA CA",
    "formHint": "ghazal",
    "radif": "ہے",
    "qafiaStems": ["دل", "محفل", "ساحل"],
    "isMatla": true,
    "meter": { "system": "radif_qafia", "syllablesPerLine": [14, 14, 13, 14, 14, 14] }
  }
}
```

## 6. Social Graph, Engagement & Collections

All toggleable write actions (`like`, `follow`, `repost`, `block`, `collection add`) are **idempotent**—repeating the same request returns `200 OK` with current state and never double-increments counters.

| Method | Path | Auth | Ownership / Rule | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/users/{userId}/follow` | `VerifiedAuth` | Cannot follow self or blocked user (`403`/`404`) | `200` | Follow user (`{ following: true, followersCount }`) |
| `DELETE` | `/users/{userId}/follow` | `Auth` | Self | `200` | Unfollow user (`{ following: false, followersCount }`) |
| `POST` | `/poems/{poemId}/like` | `VerifiedAuth` | Target must be published & not blocked | `200` | Like poem (`{ liked: true, likesCount }`) |
| `DELETE` | `/poems/{poemId}/like` | `Auth` | Self | `200` | Unlike poem (`{ liked: false, likesCount }`) |
| `POST` | `/poems/{poemId}/repost` | `VerifiedAuth` | Target must be published & not blocked | `200` | Repost poem (`{ reposted: true, repostsCount }`) |
| `DELETE` | `/poems/{poemId}/repost` | `Auth` | Self | `200` | Remove repost (`{ reposted: false, repostsCount }`) |
| `GET` | `/poems/{poemId}/comments` | `OptionalAuth` | Published poem; excludes hidden/blocked | `200` | Paginated top-level comments (`parentId IS NULL`) |
| `GET` | `/comments/{commentId}/replies` | `OptionalAuth` | Published poem; excludes hidden/blocked | `200` | Paginated depth-2 replies for a top-level comment |
| `POST` | `/poems/{poemId}/comments` | `VerifiedAuth` | Optional `parentId`: if target is already a depth-2 reply, server resolves `parentId = target.parentId` and sets `replyToUserId = target.authorId` | `201` | Create comment or reply |
| `PATCH` | `/comments/{commentId}` | `Auth` | Owner | `200` | Edit comment content (1–1,000 chars) |
| `DELETE` | `/comments/{commentId}` | `Auth` | Owner or poem author | `204` | Hard-delete leaf comment; anonymize if top-level with replies |
| `POST` | `/comments/{commentId}/like` | `VerifiedAuth` | Target visible & not blocked | `200` | Like comment (`{ liked: true, likesCount }`) |
| `DELETE` | `/comments/{commentId}/like` | `Auth` | Self | `200` | Unlike comment (`{ liked: false, likesCount }`) |
| `POST` | `/collections` | `VerifiedAuth` | Max 50 per user (`422` if exceeded) | `201` | Create collection (chapbook) |
| `GET` | `/users/{username}/collections` | `OptionalAuth` | Owner sees all; others see `isPublic = true` only | `200` | List user's collections |
| `GET` | `/collections/{collectionId}` | `OptionalAuth` | Public or owner only (`404` otherwise) | `200` | Collection metadata + paginated poems |
| `PATCH` | `/collections/{collectionId}` | `Auth` | Owner | `200` | Update name, description, `isPublic` |
| `DELETE` | `/collections/{collectionId}` | `Auth` | Owner | `204` | Delete collection |
| `POST` | `/collections/{collectionId}/poems` | `Auth` | Owner; poem must be published | `200` | Add `{ "poemId": "..." }` to collection (idempotent) |
| `DELETE` | `/collections/{collectionId}/poems/{poemId}` | `Auth` | Owner | `200` | Remove poem from collection |

## 7. Feeds, Explore, Trending, Writers & Search

| Method | Path | Auth | Rate Group | Query Params | Purpose |
| --- | --- | --- | --- | --- | --- |
| `GET` | `/feeds/for-you` | `OptionalAuth` | Feed/Search (60/m) | `?language=&limit=20&cursor=` | Ranked feed using `primaryLanguage`/`selectedLanguages` (guests default to `en` or `?language=`) |
| `GET` | `/feeds/following` | `Auth` | Feed/Search (60/m) | `?limit=20&cursor=` | Reverse-chronological poems + reposts from followed users |
| `GET` | `/explore` | `OptionalAuth` | Feed/Search (60/m) | `?language=ur&hashtag=&sort=popular\|recent&limit=20&cursor=` | Language community derived view & hashtag feed |
| `GET` | `/trending` | `OptionalAuth` | Feed/Search (60/m) | `?language=ur` | 24h Redis-cached top 10 hashtags + top 20 poems for `language` |
| `GET` | `/discover/writers` | `OptionalAuth` | Feed/Search (60/m) | `?language=&limit=20&cursor=` | Recommended active & emerging poets in viewer's languages |
| `GET` | `/search` | `OptionalAuth` | Feed/Search (60/m) | `?q=&type=all\|poems\|users&language=&limit=20&cursor=` | Normalized 5-language FTS + `pg_trgm` search (excludes blocked users) |

## 8. Async AI Endpoints (`/api/v1/poems/.../ai-analysis`, `/api/v1/ai`)

| Method | Path | Auth | Ownership & Quota | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/poems/{poemId}/ai-analysis` | `VerifiedAuth` | Owner (if draft/archived) or any verified user (if published & not blocked); returns `200` immediately if fresh (`is_stale=false`) analysis exists (0 quota); else `10/day`, 1 concurrent | `200` or `202` | Return cached analysis or enqueue Gemini literary analysis job (`{ jobId, status: "queued" }`) |
| `POST` | `/ai/generate` | `VerifiedAuth` | Self; `5/day`, 1 concurrent | `202` | Enqueue Gemini poetry draft generation (`{ jobId, status: "queued" }`) |
| `GET` | `/ai/jobs/{jobId}` | `Auth` | **Owner of `jobId` ONLY** (`404` otherwise) | `200` | Poll job status & validated result |
| `GET` | `/ai/jobs` | `Auth` | Self | `200` | List user's recent AI jobs + remaining daily quota |

```json
// POST /api/v1/ai/generate
{
  "topic": "autumn rain on cobblestones",
  "language": "en",
  "style": "lyric",
  "mood": "melancholic",
  "length": "medium"
}
```

```json
// Validated AI Analysis result schema (NO authenticity/AI-detector field)
{
  "form": "Ghazal",
  "style": "Classical romantic",
  "themes": ["longing", "solitude"],
  "rhymeScheme": "AA BA CA",
  "meter": "Consistent couplet cadence",
  "stanzaPattern": "3 couplets",
  "insights": "Uses recurring water imagery to contrast stillness with inner tension."
}
```

## 9. Notifications & Realtime SSE (`/api/v1/notifications`, `/api/v1/events`)

| Method | Path | Auth | Status | Purpose |
| --- | --- | --- | --- | --- |
| `GET` | `/notifications` | `Auth` | `200` | Paginated notifications + `unreadCount` |
| `POST` | `/notifications/{notificationId}/read` | `Auth` (owner) | `200` | Mark single notification read |
| `POST` | `/notifications/read-all` | `Auth` | `200` | Mark all unread notifications read |
| `GET` | `/notifications/preferences` | `Auth` | `200` | Get per-type notification booleans |
| `PATCH` | `/notifications/preferences` | `Auth` | `200` | Update per-type notification booleans |
| `POST` | `/events/ticket` | `Auth` | `201` | Issue single-use 30s opaque SSE ticket in Redis |
| `GET` | `/events/stream?ticket=<ticket>` | Valid Ticket | `200` (`text/event-stream`) | Live SSE stream (`: ping` every 25s) |

### SSE Event Frame Format

```text
id: 0194f2a8-1234-7000-8000-000000000099
event: notification
data: {"id":"0194f2a8-...","type":"poem_liked","actor":{"username":"ayse"},"targetType":"poem","targetId":"0194f2a8-...","createdAt":"2026-12-14T20:00:00Z"}

event: ai_job_completed
data: {"jobId":"0194f2a8-...","jobType":"analysis","status":"completed","poemId":"0194f2a8-..."}
```

## 10. Safety & Lightweight Admin Endpoints (M1 Safety / M2 Admin)

| Method | Path | Auth | Rule / Audit | Status | Purpose |
| --- | --- | --- | --- | --- | --- |
| `POST` | `/users/{userId}/block` | `Auth` | Cannot block self; severs mutual follows atomically | `200` | Block user (idempotent) |
| `DELETE` | `/users/{userId}/block` | `Auth` | Self | `200` | Unblock user |
| `GET` | `/users/me/blocks` | `Auth` | Self | `200` | Paginated list of blocked users |
| `POST` | `/reports` | `VerifiedAuth` | Target (`poem\|comment\|user`) must exist | `201` | Submit content/user safety report |
| `GET` | `/admin/reports` | `Admin` | M2; `?status=open\|resolved\|dismissed` | `200` | Paginated moderation report queue |
| `POST` | `/admin/reports/{reportId}/resolve` | `Admin` | M2; writes `admin_audit_logs` (`resolve_report\|dismiss_report`) | `200` | Resolve or dismiss a report with required `reason` |
| `POST` | `/admin/poems/{poemId}/visibility` | `Admin` | M2; writes `admin_audit_logs` (`hide_poem\|unhide_poem`) | `200` | Toggle `is_hidden` on violating poem |
| `POST` | `/admin/comments/{commentId}/visibility` | `Admin` | M2; writes `admin_audit_logs` (`hide_comment\|unhide_comment`) | `200` | Toggle `is_hidden` on violating comment |
| `POST` | `/admin/users/{userId}/status` | `Admin` | M2; writes `admin_audit_logs` (`suspend_user\|unsuspend_user`) | `200` | Suspend/unsuspend user & revoke all refresh tokens on suspend |
| `GET` | `/admin/audit-logs` | `Admin` | M2; read-only | `200` | Paginated immutable admin action history |

## 11. Standard Public Error Codes Catalog

| Code | HTTP | Meaning |
| --- | --- | --- |
| `BAD_REQUEST` | `400` | Malformed JSON, invalid UUID/cursor, or missing CSRF header |
| `UNAUTHENTICATED` | `401` | Missing or expired access JWT |
| `INVALID_CREDENTIALS` | `401` | Wrong email or password (anti-enumeration) |
| `TOKEN_REUSE_DETECTED` | `401` | Refresh token reuse detected; entire session family revoked |
| `EMAIL_NOT_VERIFIED` | `403` | Action requires verified email address |
| `ACCOUNT_SUSPENDED` | `403` | User account suspended by administration |
| `FORBIDDEN` | `403` | Authenticated user lacks ownership or `admin` role |
| `NOT_FOUND` | `404` | Resource missing, hidden, or inaccessible due to block/draft privacy |
| `USERNAME_TAKEN` | `409` | Requested public username already exists |
| `REGISTRATION_CONFLICT` | `409` | Account registration conflict (anti-enumeration for email) |
| `EMAIL_EXISTS_UNVERIFIED` | `409` | Google OAuth blocked until existing password account verifies email |
| `AI_JOB_IN_PROGRESS` | `409` | User already has an active queued/processing AI job |
| `ONBOARDING_REQUIRED` | `422` | First-time Google signup requires `username`, consent flags, and languages |
| `VALIDATION_ERROR` | `422` | Field or domain constraint failure (includes `fields` map) |
| `RATE_LIMITED` | `429` | Sliding-window rate limit exceeded (`Retry-After` set) |
| `AI_QUOTA_EXCEEDED` | `429` | Daily AI analysis (`10`) or generation (`5`) quota exhausted |
| `INTERNAL_ERROR` | `500` | Generic internal server error |