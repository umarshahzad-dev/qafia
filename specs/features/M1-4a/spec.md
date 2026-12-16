# Feature Spec: M1-4a — Poems Lifecycle & Hashtags API

> **Slice:** `M1-4a` (Milestone 1 — Core MVP Platform)
> **Sources of Truth:** `specs/vision.md`, `specs/architecture.md`, `specs/data-model.md`, `specs/api-contract.md`, `specs/roadmap.md`
> **Scope:** Pure backend API slice (`apps/api`, generated `openapi.yaml` & `packages/api-client`). Zero DB schema migrations required (all tables/indexes exist from `M0-2`).

---

## 1. Objective & Boundaries

Implement the full poem authoring, publishing, editing, state-transition, deletion, hashtag, and listing API in `apps/api/internal/poems`, wired to the pure Go `internal/textnorm` and `internal/prosody` packages and transactional PostgreSQL counters.

### In Scope
- New `apps/api/internal/poems` package (`service.go`, `handler.go`, `cursor.go`, `poems_test.go`).
- New `apps/api/db/queries/poems.sql` queries compiled via `sqlc`.
- New `platform.RateLimitPublish` rule (`10 req / 1 hr` per user) in `apps/api/internal/platform/ratelimit.go`.
- Route registration in `apps/api/cmd/api/main.go` (live server + `--export-openapi`).
- Contract regeneration via `make gen` (`sqlc`, `openapi.yaml`, `packages/api-client`).
- `specs/codebase-map.md` update to register `internal/poems/`.

### Out of Scope (Explicit Non-Goals)
- Collections / Chapbooks (`M1-4b`).
- Web RTL editor, poem reader, or Share Card UI (`M1-4c`).
- Social mutations (`like`, `repost`, `comment`, `follow`, `block`, `report` — `M1-5a`).
- Feeds, Explore, Trending, Writers, Search (`M1-6a`).
- Notifications/SSE (`M1-7a`), Async Gemini AI jobs (`M1-7b`), Admin moderation (`M2`).
- Anything in `docs/DEFERRED.md`.

---

## 2. Endpoints, Auth & Rate Limits

| Method | Path | OperationID | Auth Gate | Rate Limit | Status | Purpose |
| --- | --- | --- | --- | --- | --- | --- |
| `POST` | `/api/v1/poems/detect-language` | `poems-detect-language` | `Auth` | `RateLimitRead` (60/m user) | `200` | Deterministic Unicode script/language detection (`< 5ms`) |
| `POST` | `/api/v1/poems` | `poems-create` | `Auth` (`VerifiedAuth` if `publish=true`) | `RateLimitPublish` (10/hr user, only if `publish=true`) | `201` | Create `draft` or publish immediately |
| `GET` | `/api/v1/poems/mine` | `poems-list-mine` | `Auth` | `RateLimitRead` (60/m user) | `200` | Cursor-paginated own poems (`?status=draft\|published\|archived`) |
| `GET` | `/api/v1/poems/{poemId}` | `poems-get` | `OptionalAuth` | `RateLimitRead` (60/m user/IP) | `200` | Single poem + author + hashtags + `prosodyResult` + `aiAnalysis` |
| `PATCH` | `/api/v1/poems/{poemId}` | `poems-update` | `Auth` (owner) | None | `200` | Partial update; recomputes prosody & `search_text`; marks AI `is_stale=true` |
| `POST` | `/api/v1/poems/{poemId}/publish` | `poems-publish` | `VerifiedAuth` (owner) | `RateLimitPublish` (10/hr user) | `200` | `draft\|archived -> published`, prosody, `+1 poems_count`, auto-add lang |
| `POST` | `/api/v1/poems/{poemId}/unpublish` | `poems-unpublish` | `Auth` (owner) | None | `200` | `published -> draft`, `-1 poems_count` |
| `POST` | `/api/v1/poems/{poemId}/archive` | `poems-archive` | `Auth` (owner) | None | `200` | `published -> archived`, `-1 poems_count` |
| `DELETE` | `/api/v1/poems/{poemId}` | `poems-delete` | `Auth` (owner) | None | `204` | Hard-delete poem, cascade relations, adjust `poems_count` & collection counts |
| `GET` | `/api/v1/users/{username}/poems` | `users-list-poems` | `OptionalAuth` | `RateLimitRead` (60/m user/IP) | `200` | Cursor-paginated published poems (`?language=&limit=&cursor=`) |

### `platform.RateLimitPublish`
- Add to `apps/api/internal/platform/ratelimit.go`:
  - `Group: "publish"`, `Limit: 10`, `Window: time.Hour`, `FailMode: FailOpen`.
- Evaluated in service logic strictly when an operation will publish (`POST /poems` with `publish=true` after verification & validation; `POST /poems/{poemId}/publish` after ownership & state validation) so drafts and rejected/invalid requests never burn an author's publish quota.

---

## 3. Data Transfer Objects & Payloads

### `POST /api/v1/poems/detect-language`
- Request: `{ "text": "..." }` (max `15000` runes; empty/whitespace returns `{ language: "en", confidence: 0, script: "unknown", direction: "ltr" }`).
- Response (`200`):
  ```json
  {
    "data": {
      "language": "ur",
      "confidence": 0.982,
      "script": "arabic",
      "direction": "rtl"
    }
  }
  ```
  (`direction` is `"rtl"` for `ur`/`ar`, `"ltr"` otherwise.)

### `POST /api/v1/poems`
- Request:
  ```json
  {
    "title": "Evening in Konya",
    "content": "Line one...\nLine two...\n\nStanza two...",
    "language": "tr",
    "secondaryLanguages": ["en"],
    "hashtags": ["aksam", "siir"],
    "publish": true
  }
  ```
- Response (`201`): `{ "data": PoemDTO, "meta": { "addedLanguage": "tr" } }` (`meta` omitted unless publishing auto-added a language to `users.selected_languages`).

### `PATCH /api/v1/poems/{poemId}`
- Request (all fields optional pointers; server-owned fields like `authorId`, `status`, `isHidden`, counters are not accepted):
  ```json
  {
    "title": "...",
    "content": "...",
    "language": "tr",
    "secondaryLanguages": ["en"],
    "hashtags": ["aksam"]
  }
  ```
- Response (`200`): `{ "data": PoemDTO }`.

### `PoemDTO`
```json
{
  "id": "0194f2a8-...",
  "author": {
    "id": "0194f2a8-...",
    "username": "mir_taqi",
    "displayName": "Mir Taqi",
    "avatarUrl": "http://localhost:9000/qafia-media/...",
    "primaryLanguage": "ur",
    "isFollowing": false
  },
  "title": "Evening in Konya",
  "content": "Line one...\nLine two...\n\nStanza two...",
  "language": "tr",
  "secondaryLanguages": ["en"],
  "hashtags": ["aksam", "siir"],
  "status": "published",
  "prosodyResult": { "...": "prosody.Result" },
  "aiAnalysis": null,
  "likesCount": 0,
  "commentsCount": 0,
  "repostsCount": 0,
  "isLiked": false,
  "isReposted": false,
  "publishedAt": "2026-12-16T10:00:00Z",
  "createdAt": "2026-12-16T09:55:00Z",
  "updatedAt": "2026-12-16T10:00:00Z"
}
```
- `secondaryLanguages` and `hashtags` are always JSON arrays (`[]`, never `null`).
- `hashtags` are returned in deterministic order (`normalized_tag ASC`) using `display_tag`.
- `aiAnalysis` (`*PoemAIAnalysisDTO`) is populated on `GET /poems/{poemId}` from `poem_ai_analyses` (omitted/`null` if none exists or in list views). Shape: `{ form, style, themes, rhymeScheme, meter, stanzaPattern, insights, isStale, analyzedAt }` — **no** authenticity/AI-detector field.
- `author` never exposes `email` or `password_hash`.

### Paginated List Response (`GET /poems/mine`, `GET /users/{username}/poems`)
```json
{
  "data": [ /* PoemDTO[] */ ],
  "pagination": {
    "nextCursor": "eyJ0cyI6IjIwMjYtMTItMTZUMTA6MDA6MDBaIiwiaWQiOiIwMTk0ZjJhOC0uLi4ifQ",
    "hasMore": true
  }
}
```
- `nextCursor` is `""` (or omitted) when `hasMore == false`.

---

## 4. Domain Rules, Validation & Invariants

### 4.1 Field Validation (`422 VALIDATION_ERROR` with `fields` map)
- **`title`**: `strings.TrimSpace(textnorm.NormalizeNFC(raw))`; rune length `1..120`.
- **`content`**: `textnorm.NormalizeNFC(raw)` with `\r\n` and `\r` normalized to `\n`. Must preserve internal line breaks, blank lines (stanza spacing), leading indentation, and punctuation verbatim. Reject if `strings.TrimSpace(content) == ""` or rune length `< 10` or `> 15000`.
- **`language`**: trimmed lowercase; must match an active code in `languages` table (`ListActiveLanguages`).
- **`secondaryLanguages`**: max 2 items after deduplication (preserve order); every entry must be an active language code; must **not** contain `language`. On `PATCH`, validate the merged `(language, secondaryLanguages)` invariant.
- **`hashtags`**:
  - Reject if raw slice length `> 5`.
  - For each entry: NFC-normalize, trim outer whitespace, strip leading `#`.
  - Reject if empty, contains internal whitespace or `#`, or rune count `> 30`.
  - Compute `normalizedTag = textnorm.NormalizeTag(clean)` (must be `1..30` runes) and `displayTag` (lowercase clean form: `textnorm.LowerTurkish` if Turkish chars present, else `strings.ToLower`, `1..30` runes).
  - Deduplicate by `normalizedTag` preserving first-seen order.
  - Upsert into `hashtags` (`INSERT ... ON CONFLICT (normalized_tag) DO UPDATE SET normalized_tag = EXCLUDED.normalized_tag RETURNING id, normalized_tag, display_tag`) and link in `poem_hashtags`.
- **Pagination query params**:
  - `limit`: default `20`; reject with `422` if `< 1` or `> 50`.
  - `cursor`: opaque `base64.RawURLEncoding` JSON `{"ts":"<RFC3339Nano>","id":"<uuid>"}`; reject malformed syntax with `400 BAD_REQUEST`.
  - `status` (`GET /poems/mine`): optional `"" | "draft" | "published" | "archived"`; any other value -> `422`.
  - `language` (`GET /users/{username}/poems`): optional; if non-empty, must be an active language code -> else `422`.

### 4.2 Synchronous Prosody, Search Text & Stale AI Flag
- **`prosody_result`**: Compute `prosody.Analyze(language, content)` synchronously (`< 5ms`) on `POST /poems`, `PATCH /poems/{poemId}`, and `POST /poems/{poemId}/publish`, marshaled to JSONB.
- **`search_text`**: Compute via `textnorm.NormalizeSearch(language, strings.Join(parts, " "))` combining `title`, `content`, and hashtag display/normalized tokens on create, update, and publish. PostgreSQL maintains `search_vector` via its `GENERATED ALWAYS` column.
- **AI staleness**: On `PATCH /poems/{poemId}`, when the poem is `published` (or whenever `title`, `content`, or `language` changed), execute `UPDATE poem_ai_analyses SET is_stale = TRUE, updated_at = NOW() WHERE poem_id = $1 AND is_stale = FALSE` in the same SQL transaction. Never call Gemini.

### 4.3 Lifecycle State Machine & Atomic `users.poems_count`
All state transitions and deletions run inside a single SQL transaction locking the poem row first (`SELECT ... FOR UPDATE`) to guarantee consistent lock ordering (`poems` -> `users`, deadlock-free) and zero counter drift under concurrency:

| Action | Allowed From | New Status | `published_at` | `users.poems_count` Delta | Auto-Add Language | Invalid State Response |
| --- | --- | --- | --- | --- | --- | --- |
| `POST /poems` (`publish=false`) | — | `draft` | `NULL` | `0` | No | — |
| `POST /poems` (`publish=true`) | — | `published` | `NOW()` | `+1` | Yes | — |
| `POST /publish` | `draft`, `archived` | `published` | `COALESCE(published_at, NOW())` | `+1` (if `!is_hidden`) | Yes | `409 CONFLICT` if already `published` |
| `POST /unpublish` | `published` | `draft` | unchanged | `-1` (if `!is_hidden`) | No | `409 CONFLICT` if not `published` |
| `POST /archive` | `published` | `archived` | unchanged | `-1` (if `!is_hidden`) | No | `409 CONFLICT` if not `published` |
| `DELETE` | any | deleted | — | `-1` (if `published && !is_hidden`) | No | — |

- **Auto-add language on publish** (and when `PATCH` changes `language` of an already-published poem):
  - Inside the same transaction, if `NOT ($lang = ANY(selected_languages)) AND cardinality(selected_languages) < 5`, append `$lang` via `array_append(selected_languages, $lang)` and return `meta.addedLanguage = $lang` on create/publish responses.
- **Collection counter integrity on `DELETE`**:
  - Inside the delete transaction before `DELETE FROM poems`, decrement `collections.poems_count = GREATEST(poems_count - 1, 0)` for all collections joined via `collection_poems WHERE poem_id = $1`.
- **Preserving `published_at` on `archived -> published`**:
  - `COALESCE(published_at, NOW())` keeps the original publication timestamp so archiving and republishing cannot game feed recency decay.

### 4.4 Security, Ownership, IDOR & Bidirectional Blocks
- **Server-owned identity:** `author_id` always comes from JWT `Principal.UserID`.
- **Verification gate:** Unverified users (`email_verified = false`) receive `403 EMAIL_NOT_VERIFIED` on `POST /poems` (`publish=true`) and `POST /poems/{poemId}/publish`, while retaining full draft creation/editing/deletion access.
- **`GET /poems/{poemId}`:**
  - Return `404 NOT_FOUND` if: poem missing, author `status != 'active'`, `poem.is_hidden == true`, bidirectional block exists between viewer and author, OR `poem.status != 'published'` when viewer is not the author.
- **Owner-only mutations (`PATCH`, `/publish`, `/unpublish`, `/archive`, `DELETE`):**
  - Missing poem -> `404 NOT_FOUND`.
  - Non-owner -> `404 NOT_FOUND` if `status != 'published'` or `is_hidden` or bidirectional block exists (prevents draft existence leaks); `403 FORBIDDEN` if publicly visible poem owned by another user.
- **`GET /users/{username}/poems`:**
  - Return `404 NOT_FOUND` if target user missing, suspended (`status != 'active'`), or bidirectional block exists with viewer.
  - Strictly returns `status = 'published' AND is_hidden = FALSE` ordered by `(published_at DESC, id DESC)`.
- **`GET /poems/mine`:**
  - Lists only `author_id = principal.UserID`.
  - Ordered by `(published_at DESC, id DESC)` when `status == "published"`, and `(updated_at DESC, id DESC)` when `status` is `"draft"`, `"archived"`, or omitted.
- **No N+1 queries:** List endpoints batch-fetch hashtags for the page's poem IDs in a single `ListHashtagsByPoemIDs` query.

---

## 5. Planned File Changes

1. `apps/api/db/queries/poems.sql` — `sqlc` queries for poems CRUD, `FOR UPDATE` locking, atomic `users.poems_count` + `selected_languages` append, hashtag upsert/replace/batch-read, `poem_ai_analyses` staleness update, collection count adjustment on delete, and keyset-paginated listing (`mine` + `by username`).
2. `apps/api/internal/db/*` — Regenerated via `sqlc generate`.
3. `apps/api/internal/platform/ratelimit.go` — Add `RateLimitPublish` (`10 req / 1 hr`).
4. `apps/api/internal/poems/cursor.go` — Opaque base64url `(ts, id)` cursor encode/decode + limit validation.
5. `apps/api/internal/poems/service.go` — Validation, DTO builders, prosody/textnorm integration, transactional lifecycle & hashtag mutations, read visibility/block enforcement.
6. `apps/api/internal/poems/handler.go` — Huma v2 route registration for all 10 endpoints.
7. `apps/api/internal/poems/poems_test.go` — Unit + `testcontainers-go` (Postgres + Redis) integration, IDOR, block, rate-limit, and parallel concurrency tests.
8. `apps/api/cmd/api/main.go` — Wire `poems.NewService` + `poems.RegisterRoutes` in live server and `exportOpenAPI`.
9. `apps/api/openapi.yaml` & `packages/api-client/src/schema.d.ts` — Regenerated via `make gen`.
10. `specs/codebase-map.md` — Add `internal/poems/` to `apps/api/` entry.

---

## 6. Verification & Acceptance Criteria

- [x] **Unit tests:** Validation edge cases (rune limits, line-break/NFC preservation, secondary-lang exclusions, hashtag normalization/dedupe, cursor encode/decode).
- [x] **Integration tests (`testcontainers-go` Postgres + Redis):**
  - `POST /poems/detect-language` across `en`, `ur`, `tr`, `bn`, `ar`, empty input, and `>15000` runes (`422`).
  - Unverified user can create/edit/delete drafts (`201`/`200`/`204`), gets `403 EMAIL_NOT_VERIFIED` on direct publish and `/publish`.
  - Direct publish & `/publish` compute `prosodyResult` and `search_text`, increment `users.poems_count`, and auto-add missing language to `users.selected_languages` (returning `meta.addedLanguage`).
  - `PATCH /poems/{poemId}` updates partial fields, replaces hashtags cleanly, recomputes prosody/`search_text`, and sets `poem_ai_analyses.is_stale = TRUE` on published poem edits.
  - Lifecycle transitions enforce state machine (`409 CONFLICT` on invalid transitions) and preserve `published_at` on `archived -> published`.
  - Bidirectional block, suspended author, hidden poem, and non-owner draft access all return `404 NOT_FOUND`; non-owner mutation on public poem returns `403 FORBIDDEN`.
  - `DELETE /poems/{poemId}` cascades dependents, decrements `users.poems_count` iff `published && !is_hidden`, and decrements `collections.poems_count` for containing collections.
  - `GET /poems/mine` and `GET /users/{username}/poems` support filters and keyset cursor pagination with zero duplicates/skips, reject `limit > 50` (`422`) and bad cursor (`400`).
  - Parallel concurrency tests: 10 concurrent `POST /publish` on one draft yield 1 success + 9 `409` with `poems_count == 1`; concurrent `unpublish` + `DELETE` leave `poems_count == 0`.
  - Publish rate limit enforces `10/hr` per user (`429 RATE_LIMITED` + `Retry-After`) without limiting draft creation.
- [x] **Codegen & Full Gate:** `make gen` produces clean OpenAPI + `@qafia/api-client`; `make check` passes with zero errors (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`).
- [x] **MCP Browser Check:** Not required (pure Go/API slice per `AGENTS.md`).
