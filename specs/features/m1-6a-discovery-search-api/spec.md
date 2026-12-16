# M1-6a — Feeds, Explore, Trending, Writers & Search API

> Roadmap Slice: **M1-6a** (`apps/api`, `packages/api-client`). Backend-only discovery, ranked feeds, 24h cached trending worker, writer discovery, and 5-language search.

## Assumptions

- **Schema complete:** All required tables and indexes (`poems`, `users`, `follows`, `blocks`, `poem_likes`, `reposts`, `hashtags`, `poem_hashtags`, `languages`, `media_assets`, `poem_ai_analyses`, `idx_poems_published_lang_recent`, `idx_poems_published_recent`, `idx_poems_search_vector`, `idx_poems_search_text_trgm`, `idx_users_username_trgm`, `idx_users_display_name_trgm`, `idx_users_selected_langs_gin`) already exist in M0-2 migrations; **zero SQL migrations** are needed.
- **`For You` explicit `?language=` filter:** When `?language=<code>` is omitted, authenticated users rank with `(primaryLanguage -> 2.0, other selectedLanguages -> 1.3, fallback -> 0.4)` and guests default to `('en' -> 2.0, fallback -> 0.4)`. When `?language=<code>` is explicitly provided, `GET /feeds/for-you` filters strictly to `p.language = $language` (using `2.0` weight) so language-scoped ranking never leaks unrelated scripts.
- **Shared pagination & DTO reuse:** All paginated discovery responses reuse `platform.PaginationDTO` and `platform.ValidatePageLimit` (promoted to `apps/api/internal/platform/pagination.go` in M1-5a) so Huma emits one `PaginationDTO` OpenAPI schema. `GET /feeds/following` reuses `platform.EncodeCursor` / `platform.DecodeCursor` (`base64.RawURLEncoding` JSON `{"ts":"<RFC3339Nano>","id":"<uuid>"}`) directly; multi-field cursors (`ForYouCursor`, `ExploreCursor`, `ScoreIDCursor`) use the same `base64.RawURLEncoding` JSON convention and return `platform.BadRequest` (`400 BAD_REQUEST`) on invalid/mismatched tokens. Poem items across `For You`, `Explore`, `Trending`, `Search`, and `Following` (`FollowingFeedItemDTO.poem`) reuse `poems.PoemDTO` (including `author`, `hashtags`, `prosodyResult`, `aiAnalysis`, `isLiked`, `isReposted`, `author.isFollowing`).
- **Canonical bidirectional block & active-user SQL rule:** Every discovery query joins `users u` with `u.status = 'active'` (including `ListTrendingHashtags24h`, `ListTrendingPoemIDs24h`, `SearchPoems`, `SearchUsers`, and both author & reposter in `ListFollowingFeedItems`) and enforces the identical viewer block predicate `($viewer_id IS NULL OR NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker_id = $viewer_id AND b.blocked_id = $target_user_id) OR (b.blocker_id = $target_user_id AND b.blocked_id = $viewer_id)))` across `For You` (both `"hot"` and `"archive"` phases), `Following` (checked against both `actor_id` and non-null `reposted_by`), `Explore` (`popular` and `recent`), `Trending` (during `GetDiscoveryPoemsByIDs` hydration), `Discover Writers`, and `Search` (`SearchPoems` and `SearchUsers`).
- **Trending cache resilience:** Redis stores top 10 hashtags (`trending:tags:{lang}`) and top 20 ranked poem IDs (`trending:poems:{lang}`) with a 30m TTL, refreshed every 15m by `asynq`. On cache miss or Redis outage, `GET /trending` computes the 24h query live and best-effort backfills Redis; poem IDs are always hydrated through Postgres with live visibility + viewer block filtering so newly hidden/deleted/blocked poems never leak from cache.
- **`GET /search` pagination on `type=all`:** `GET /api/v1/search` returns `{ data: SearchResultDTO, pagination: platform.PaginationDTO }` where `SearchResultDTO` is `{ poems: poems.PoemDTO[], users: WriterSummaryDTO[], hasMoreUsers: bool }`. `type=all` returns up to `min(limit, 5)` matching writers (`users` + `hasMoreUsers`) on page 1 alongside cursor-paginated `poems` (`users` is `[]` on `page > 1` or `type=poems`; `poems` is `[]` on `type=users`); switching to `type=users` paginates all matching users with its own cursor. Passing a cursor from a different `type` returns `400 BAD_REQUEST`.

## Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **Ranked `For You` Feed (`GET /api/v1/feeds/for-you`)** | `OptionalAuth`, `RateLimitRead` (`60/m`). Query params: `language` (optional active code), `limit` (`1..50`, default `20`), `cursor` (opaque base64url). Phase `"hot"` scores 30-day published non-hidden active-author poems via `specs/data-model.md` §8.1 relative to cursor-pinned `anchor_ts` and orders by `(rank_score DESC, id DESC)`. When Phase `"hot"` yields `<= limit` rows, transparently transitions to Phase `"archive"` (`published_at < anchor_ts - 30d`, `ORDER BY published_at DESC, id DESC`) in the same or subsequent page with zero duplicates/skips. Excludes bidirectionally blocked authors when authenticated. Invalid `language` or `limit` -> `422 VALIDATION_ERROR`; malformed cursor -> `400 BAD_REQUEST`. |
| **R2** | **Chronological `Following` Feed (`GET /api/v1/feeds/following`)** | `Auth` (`401 UNAUTHENTICATED` for guests), `RateLimitRead`. Returns `UNION ALL` of followed users' published poems (`type: "poem"`) and reposts of published poems (`type: "repost"`, `repostedBy` populated) ordered by `(activity_at DESC, item_id DESC)` with keyset cursor pagination. Excludes hidden poems, suspended authors/reposters, and bidirectionally blocked users (blocking either original author OR reposter hides the item). |
| **R3** | **Explore & Hashtag Feed (`GET /api/v1/explore`)** | `OptionalAuth`, `RateLimitRead`. Query params: `language` (optional active code), `hashtag` (optional; strip leading `#`, validate `1..30` runes, normalize via `textnorm.NormalizeTag`), `sort` (`popular` \| `recent`, default `popular`), `limit` (`1..50`), `cursor`. `sort=recent` paginates by `(published_at DESC, id DESC)`; `sort=popular` paginates stably with `anchor_ts` + engagement/recency score. Filters hidden/draft/archived/suspended/blocked content. Mismatched `sort` cursor -> `400 BAD_REQUEST`; invalid `language`/`hashtag`/`sort`/`limit` -> `422 VALIDATION_ERROR`. |
| **R4** | **24h Trending Worker & API (`GET /api/v1/trending`)** | `OptionalAuth`, `RateLimitRead`. Query param: `language` (optional active code; defaults to viewer `primaryLanguage` or `"en"`). Worker registers `discovery:refresh_trending` every 15m (`*/15 * * * *`, `MaxRetry(3)`) plus non-fatal startup warm-up, populating Redis keys `trending:tags:{lang}` (top 10 hashtags per `specs/data-model.md` §8.5) and `trending:poems:{lang}` (top 20 poems over 24h) with 30m TTL. HTTP endpoint reads Redis (falling back to live SQL on miss/Redis error), hydrates poems in cached rank order while excluding deleted/unpublished/hidden/suspended/blocked poems, and returns `{ language, windowHours: 24, computedAt, hashtags, poems }`. |
| **R5** | **Writer Discovery (`GET /api/v1/discover/writers`)** | `OptionalAuth`, `RateLimitRead`. Query params: `language` (optional active code), `limit` (`1..50`), `cursor`. Implements `specs/data-model.md` §8.4 (`status = 'active'`, `poems_count > 0`, `selected_languages && $target_langs`, emerging-writer boost for `followers_count < 50`), excluding self, already-followed users, and bidirectionally blocked users. Stable keyset pagination on `(writer_score DESC, u.id DESC)`. Never exposes `email` or `password_hash`. |
| **R6** | **5-Language Normalized Search (`GET /api/v1/search`)** | `OptionalAuth`, `RateLimitRead`. Query params: `q` (required trimmed `1..100` runes; missing/blank/`>100` -> `422`), `type` (`all` \| `poems` \| `users`, default `all`), `language` (optional active code), `limit` (`1..50`), `cursor`. Normalizes poem query with `textnorm.NormalizeQuery(lang, q)` and queries `search_vector @@ plainto_tsquery('simple', $norm)` OR `search_text % $norm` (`specs/data-model.md` §8.3); normalizes user query (NFC lowercase, optional leading `@` stripped) against `users.username` and `lower(display_name)` (`pg_trgm` + prefix match). Verifies cross-script/diacritic matches across all 5 languages (`en`, `ur` harakat/Alef/Yeh, `tr` `İ/ı` + ASCII fold, `bn` Nukta/ZWJ, `ar` harakat/Alef/Teh Marbuta). Excludes drafts, hidden poems, suspended users, and bidirectionally blocked users. |
| **R7** | **OpenAPI & TypeScript Client Sync** | `make gen` regenerates `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`, and `packages/api-client/src/index.ts` exports clean typed aliases (`FeedActor`, `FollowingFeedItem`, `Trending`, `TrendingHashtag`, `WriterSummary`, `SearchResult`). |

## Non-Goals

- No frontend UI routes or components (deferred to **M1-6b**).
- No social write endpoints (`follow`, `like`, `repost`, `block` belong to **M1-5a**).
- No 100k-poem `cmd/seed`, `k6`, or 50-query precision/recall benchmark suite (Milestone 2).
- No external search cluster (Elasticsearch/Typesense) or deferred features (`docs/DEFERRED.md`).

## Ordered Implementation Plan

1. **SQL Queries (`apps/api/db/queries/discovery.sql`) + `sqlc generate`:**
   - Add compile-time typed `sqlc` queries for:
     - `ListForYouHotPoems` & `ListForYouArchivePoems` (30-day ranked + older fallback, active authors, bidirectional block check, optional `lang_filter`, `float8` keyset).
     - `ListFollowingFeedItems` (`UNION ALL` poems + reposts, bidirectional block check on both `actor_id` and `reposted_by`, `(activity_at, item_id)` keyset).
     - `ListExploreRecentPoems` & `ListExplorePopularPoems` (optional `language`, optional `normalized_tag`, active authors, bidirectional block check).
     - `ListTrendingHashtags24h` & `ListTrendingPoemIDs24h` (per-language 24h top 10 hashtags & top 20 poems).
     - `ListDiscoverWriters` (active poets with `poems_count > 0`, `selected_languages && $target_langs`, emerging boost, excludes self/followed/blocked).
     - `SearchPoems` (FTS + `pg_trgm`, optional `language`, block-filtered, `float8` relevance keyset) & `SearchUsers` (exact/prefix/`pg_trgm` on `username` & `lower(display_name)`, optional `language`, block-filtered).
     - `GetDiscoveryPoemsByIDs` & `GetDiscoveryUsersByIDs` (batch hydration preserving viewer `isLiked`/`isReposted`/`isFollowing`, active avatars, `poem_ai_analyses`, and live visibility/block checks).
2. **Discovery Package (`apps/api/internal/discovery/`):**
   - `dto.go`: Reuses `platform.PaginationDTO` and `poems.PoemDTO` with exact JSON field names:
     - `FeedActorDTO`: `{ id, username, displayName, avatarUrl }`
     - `FollowingFeedItemDTO`: `{ type: "poem"|"repost", activityAt, repostedBy?: FeedActorDTO, poem: poems.PoemDTO }`
     - `WriterSummaryDTO`: `{ id, username, displayName, avatarUrl, bio, primaryLanguage, selectedLanguages, poemsCount, followersCount, isFollowing }`
     - `TrendingHashtagDTO`: `{ normalizedTag, displayTag, poemCount, engagementScore }`
     - `TrendingDTO`: `{ language, windowHours, computedAt, hashtags: TrendingHashtagDTO[], poems: poems.PoemDTO[] }`
     - `SearchResultDTO`: `{ poems: poems.PoemDTO[], users: WriterSummaryDTO[], hasMoreUsers }`
   - `cursor.go`: Reuses `platform.EncodeCursor` / `platform.DecodeCursor` (`{"ts","id"}` `base64.RawURLEncoding`) for `Following`, plus `base64.RawURLEncoding` JSON encode/decode/validation for `ForYouCursor` (`anchor`, `phase`, `score`, `ts`, `id`), `ExploreCursor` (`sort`, `anchor`, `score`, `ts`, `id`), and `ScoreIDCursor` (`scope`, `type`, `score`, `id`).
   - `service.go`: Business logic for all 6 endpoints, `platform.ValidatePageLimit`, active-language cache/validation, batch poem/hashtag/author hydration (reusing `poems.PoemDTO` and `s3PublicBaseURL` media URL construction matching `internal/poems` & `internal/users`), `textnorm.NormalizeQuery` / `textnorm.NormalizeTag`, Redis trending cache read/write + live fallback.
   - `trending_worker.go`: `TrendingRefresher` computing 24h top 10 hashtags + top 20 poem IDs across all active languages and writing `trending:tags:{lang}` / `trending:poems:{lang}` (TTL 30m).
   - `handler.go`: Huma v2 route registration (`RegisterRoutes`) for all 6 endpoints with exact `OperationID`s (`feeds-for-you`, `feeds-following`, `discovery-explore`, `discovery-trending`, `discovery-writers`, `discovery-search`), `OptionalAuth` / `Auth`, and `platform.RateLimitRead` middleware.
3. **Platform & Process Wiring:**
   - `apps/api/internal/platform/tasks.go`: Add `TaskTypeDiscoveryRefreshTrending = "discovery:refresh_trending"`, `TrendingRefresher` callback on `WorkerHandlers`, and mux handler.
   - `apps/api/cmd/api/main.go`: Construct `discovery.NewService(...)`, register routes in `RegisterV1` and `exportOpenAPI`.
   - `apps/api/cmd/worker/main.go`: Initialize `redisClient` + `discovery.NewTrendingRefresher(...)`, wire into `WorkerHandlers`, register `*/15 * * * *` cron task on `asynq.Scheduler`, and run non-fatal initial refresh on boot.
4. **Codegen & Shared Client Exports:**
   - Run `make gen` to update `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
   - Export new schema type aliases in `packages/api-client/src/index.ts`.
   - Update `specs/codebase-map.md` (add `internal/discovery/` to Go API entry files).
5. **Integration Tests (`apps/api/internal/discovery/discovery_test.go`):**
   - `testcontainers-go` PostgreSQL 16 + Redis 7 integration suite covering:
     - `For You` language/follow/engagement ranking order, `anchor_ts` pagination stability (zero duplicates/skips across pages), hot->archive 30-day transition, guest vs authenticated weighting, explicit `?language=`, bidirectional block exclusion, suspended/hidden/draft exclusion.
     - `Following` chronological merge of poems + reposts, cursor pagination, unauthenticated `401`, bidirectional block exclusion for both original author and reposter.
     - `Explore` `popular` vs `recent` sort, language + normalized hashtag filters (including `#` prefix & Urdu/Turkish tags), cursor validation errors.
     - `Trending` worker execution populating Redis keys (`trending:tags:{lang}`, `trending:poems:{lang}` with TTL), cache hit read, cache miss fallback, and viewer-side filtering of blocked/deleted/hidden poems from cached IDs.
     - `Discover Writers` language matching, emerging-writer boost (`followers_count < 50`), exclusion of self/followed/blocked/suspended/0-poem users, zero PII (`email`) leak.
     - `Search` across `all`/`poems`/`users`, 5-language normalization (Turkish `İ/ı` + ASCII fold, Urdu/Arabic diacritics/Alef/Yeh/Kaf, Bengali Nukta/ZWJ, trigram typo fallback), block filtering, validation errors (`q` blank / `>100`, `limit > 50`), and `RateLimitRead` (`429`).

## Verification Checklist

- **Targeted iteration:** `go test -race -v ./internal/discovery/...` and `go test -race ./internal/platform/... ./cmd/...`.
- **Codegen check:** `make gen` completes cleanly with synced `openapi.yaml` and `packages/api-client/src/schema.d.ts`.
- **Final gate:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`) passes with zero warnings/errors.
- **Runtime / MCP smoke check:** Not warranted (pure Go API + worker slice; covered by real Postgres + Redis `testcontainers-go` integration tests).
- **Manual checks:** None required beyond `make check`.
