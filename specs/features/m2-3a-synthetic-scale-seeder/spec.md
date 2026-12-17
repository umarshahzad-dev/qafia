# M2-3a — Synthetic Scale Seeder (`cmd/seed`)

## 1. Assumptions, Requirements & Non-Goals

### Assumptions
- All seeder code lives in `apps/api/cmd/seed/` (`main.go`, `corpus.go`, `generator.go`, `loader.go`, `seed_test.go`), matching `specs/architecture.md` §3 with zero new `internal/` packages and zero `specs/codebase-map.md` edits.
- Seeded users share a single deterministic Argon2id PHC hash (derived once via `argon2.IDKey` with a fixed seed-derived 16-byte salt matching `auth.VerifyPassword` parameters) for a known local benchmark password (`--password`, default `SeedPass123!`), enabling M2-3b `k6` login without hashing 5,000 passwords.
- Deterministic UUIDv7 values are synthesized from each record's deterministic timestamp (`anchor` offset) + deterministic PRNG bytes (`--seed`, default `42`), ensuring bit-for-bit identical IDs, rows, and ordering whenever `--seed` and `--anchor` are fixed.
- Live runs default `--anchor` to `time.Now().UTC().Truncate(time.Second)` so 24h Trending and 30d For You hot windows are immediately populated for M2-3b benchmarks; tests pass an explicit `--anchor` (RFC3339).
- Zero DB schema/migration, `sqlc`, OpenAPI, or Web changes; bulk writes use `pgx.CopyFrom` (omitting generated `poems.search_vector`).

### Requirements

| ID | Requirement | Measurable Pass/Fail Criteria |
| --- | --- | --- |
| **R1** | CLI flags, config & migrations | `go run ./cmd/seed --users N --poems M [--seed S] [--anchor RFC3339] [--reset] [--db URL] [--password P]` reads `DATABASE_URL` when `--db` is omitted, validates `N >= 1`, `M >= 0`, `len(P) >= 8`, runs `apidb.MigrateUp`, and emits a structured `slog` JSON summary (counts + elapsed ms). |
| **R2** | Production & non-empty DB safety | Refuses **all** `cmd/seed` runs (with or without `--reset`) with non-zero exit when `strings.EqualFold(APP_ENV, "production")`. On non-production DBs, fails fast if `users` or `poems` has `> 0` rows unless `--reset` is passed; `--reset` truncates seeded/app tables (`users`, `poems`, `hashtags`, `poem_hashtags`, `follows`, `blocks`, `poem_likes`, `reposts`, `comments`, `comment_likes`, `collections`, `collection_poems`, `media_assets`, `refresh_tokens`, `auth_tokens`, `notifications`, `notification_preferences`, `ai_jobs`, `poem_ai_analyses`, `reports`, `admin_audit_logs`) with `CASCADE` while preserving `languages` and `schema_migrations`. |
| **R3** | Active verified multilingual users | Seeds `N` users evenly across primary languages (`en`, `ur`, `tr`, `bn`, `ar`, ~20% each) with `role = 'user'`, `status = 'active'`, `email_verified = TRUE`, deterministic `username` (`seed_user_00001`..), lowercase `email`, `age_confirmed_at`/`terms_accepted_at`, `bio`, `location`, `influences`, and `selected_languages` (1–3 distinct languages always containing `primary_language`) so `VerifiedAuth`, `For You`, and `Discover Writers` work out of the box. |
| **R4** | 5-language realistic poem corpus | Seeds `M` poems (~20% per language across `en`, `ur`, `tr`, `bn`, `ar`) from curated combinatorial stanza/title/tag pools covering Arabic/Urdu harakat & RTL stanzas, Turkish `İ/ı`/`ğ`/`ş`/`ç`/`ö`/`ü`, Bengali nukta (`ড়`/`য়`) & ZWJ, and English rhymed/free verse. Every poem satisfies `char_length(title) 1..120`, `char_length(content) 10..15000`, valid `secondary_languages` (`0..2`, excluding primary), `search_text` via `poems.BuildSearchText`, and genuine `prosody_result` JSONB via `prosody.Analyze`. |
| **R5** | Status & timestamp distribution | Poem statuses split ~95% `published` (`is_hidden = FALSE`), ~3% `draft` (`published_at = NULL`), ~1% `archived`, ~1% `published` with `is_hidden = TRUE` (to exercise partial indexes). Published timestamps spread ~5% within `[anchor-24h, anchor]` (Trending), ~35% within `[anchor-30d, anchor-24h)` (For You hot window), and ~60% within `[anchor-180d, anchor-30d)` (archive fallback). |
| **R6** | Hashtags & social graph invariants | Seeds ~200 multilingual hashtags (`textnorm.NormalizeTag`, 1–5 tags/poem via `poem_hashtags`) and proportional skewed social activity (at `N=5000, M=100000`: ~10 follows/user, ~0.5 blocks/user, ~3 likes/poem, ~1 comment/poem with ~30% depth-2 replies, ~0.4 reposts/poem; scaled proportionally for smaller `N, M`). Strictly enforces: no self-follows/self-blocks; `follows` disjoint from `blocks` in both directions; `poem_likes`, `reposts`, and `comments` target only `status = 'published' AND is_hidden = FALSE` poems and exclude bidirectionally blocked `(actor, poemAuthor)` pairs (and `(replier, parentAuthor)` for replies); depth-2 replies reference top-level comments on the same `poem_id`. |
| **R7** | Exact denormalized counters & planner stats | Computes all 7 denormalized counters in-memory prior to `pgx.CopyFrom` (zero post-load `UPDATE` bloat) and runs `ANALYZE` on seeded tables after commit. SQL reconciliation confirms zero drift for: `users.poems_count` (strictly `status = 'published' AND is_hidden = FALSE`), `users.followers_count`, `users.following_count`, `poems.likes_count`, `poems.comments_count`, `poems.reposts_count`, and `comments.replies_count`. |
| **R8** | Determinism & queryability test (`seed_test.go`) | Fast `testcontainers-go` Postgres integration test (`--users 25 --poems 100`, fixed `--seed` and `--anchor`) verifies: (a) `APP_ENV=production` refusal (both with and without `--reset`), (b) non-empty DB refusal without `--reset`, (c) two independent runs produce identical ordered user/poem/hashtag/comment IDs, `search_text`, `prosody_result`, and row counts, (d) exact SQL reconciliation of all 7 counters + block-exclusion invariants + valid `auth.VerifyPassword` on a seeded user, and (e) non-empty results from `For You` and normalized multilingual `Search` queries across all 5 languages. |
| **R9** | Full-scale local Docker benchmark run | Running `go run ./cmd/seed --users 5000 --poems 100000 --reset` against local Docker Compose Postgres completes cleanly and logs total duration (target `< 60s`; observed manually during closeout, not a flaky CI assertion). |

### Non-Goals
- No `k6` load scripts, `EXPLAIN (ANALYZE, BUFFERS)` reports, or index tuning (M2-3b).
- No curated 50-query multilingual search precision/recall eval harness (M2-3c).
- No SQL migrations, `sqlc` query changes, OpenAPI changes, or Web UI changes (`make gen` not needed).
- No seeding of `media_assets`, `collections`, `comment_likes`, `notifications`, `ai_jobs`, `poem_ai_analyses`, `reports`, or `admin_audit_logs`.

---

## 2. Ordered Implementation Plan

1. **`apps/api/cmd/seed/corpus.go`** (create)
   - Define curated per-language (`en`, `ur`, `tr`, `bn`, `ar`) pools of poem titles, rhyming/RTL stanzas (explicitly exercising Arabic/Urdu harakat + Alef/Yeh/Kaf/Heh variants, Turkish `İ/ı/ğ/ş/ç/ö/ü`, Bengali nukta `ড়/য়` + ZWJ), multilingual hashtags (~40 per language -> ~200 total), display names, bios, locations, and comment bodies.
   - Expose deterministic assembly helpers guaranteeing all `CHECK` constraints (`title` 1..120 runes, `content` 10..15000 runes, `hashtag` 1..30 runes via `poems.ValidateHashtags`/`textnorm.NormalizeTag`).

2. **`apps/api/cmd/seed/generator.go`** (create)
   - Implement seeded PRNG (`math/rand/v2` PCG), deterministic UUIDv7 builder (`makeUUIDv7(ts, rng)` setting version 7 + RFC 4122 variant bits), and deterministic Argon2id PHC hash helper matching `auth.VerifyPassword`.
   - Generate users (`active`, `email_verified = true`, `selected_languages` 1..3 including `primary_language`), hashtags, blocks (with O(1) bidirectional blocked-pair lookup map), and follows (skewed popularity, disjoint from blocks).
   - Generate poems with 95%/3%/1%/1% status/visibility split, 5%/35%/60% published timestamp windows, `poems.BuildSearchText`, and parallel deterministic `prosody.Analyze` worker pool (ordered by poem index).
   - Generate skewed `poem_hashtags` (1..5/poem), `poem_likes`, `reposts`, and depth-2 `comments` (top-level + ~30% replies) strictly targeting `status = 'published' AND is_hidden = FALSE` poems and excluding bidirectionally blocked pairs.
   - Aggregate exact in-memory counters (`users.poems_count`, `followers_count`, `following_count`, `poems.likes_count`, `comments_count`, `reposts_count`, `comments.replies_count`) before DB load.

3. **`apps/api/cmd/seed/loader.go`** (create)
   - Implement `Run(ctx, cfg, logger)`:
     1. Reject `APP_ENV=production` immediately (regardless of `--reset`).
     2. Validate flags, run `apidb.MigrateUp`, open `platform.NewDBPool`.
     3. Check existing `users`/`poems` counts; fail fast if non-empty and `--reset` is false; if `--reset`, `TRUNCATE ... CASCADE` inside the seed transaction (never touching `languages` or `schema_migrations`).
     4. Bulk-insert via chunked `pgx.CopyFrom` in FK dependency order: `users` -> `hashtags` -> `poems` (omitting `search_vector`) -> `poem_hashtags` -> `blocks` -> `follows` -> `poem_likes` -> `reposts` -> `comments` (top-level rows before reply rows to satisfy self-FK `parent_id`).
     5. Commit transaction, then execute `ANALYZE users, hashtags, poems, poem_hashtags, blocks, follows, poem_likes, reposts, comments` and return structured `Summary` metrics.

4. **`apps/api/cmd/seed/main.go`** (edit)
   - Replace M0 stub with flag parsing (`--users`, `--poems`, `--seed`, `--anchor`, `--reset`, `--db`, `--password`), env lookup (`DATABASE_URL`, `APP_ENV`), `run(ctx, args, getenv, logger)` testable entrypoint, and `slog` JSON summary output.

5. **`apps/api/cmd/seed/seed_test.go`** (create)
   - Pure unit tests: flag validation, `APP_ENV=production` refusal (with & without `--reset`), deterministic UUIDv7 + corpus constraint checks across all 5 languages, `auth.VerifyPassword` check on deterministic Argon2id hash.
   - `testcontainers-go` Postgres integration test (`--users 25 --poems 100`, pinned `--seed 42 --anchor 2026-06-01T12:00:00Z`):
     - Non-empty DB refusal without `--reset`, then `--reset` determinism comparison across two runs (exact ordered IDs, `search_text`, `prosody_result`, row counts).
     - Exact SQL reconciliation of all 7 denormalized counters, block-exclusion invariants (`follows`, `poem_likes`, `reposts`, `comments`), depth-2 comment integrity, and non-empty `For You` + normalized 5-language `Search` (`search_vector` & `pg_trgm`) query verification.

6. **Spec/Doc Updates:** None required (`specs/architecture.md`, `specs/data-model.md`, `specs/api-contract.md`, `specs/ui-ux.md`, and `specs/codebase-map.md` already match).

---

## 3. Verification Checklist

- **Targeted iteration checks:**
  - `cd apps/api; go test -v -race ./cmd/seed`
  - `cd apps/api; golangci-lint run ./cmd/seed/...`
- **Full-scale local Docker smoke/benchmark run (logged, non-CI):**
  - Start Postgres via `docker compose up -d postgres`
  - Run `cd apps/api; go run ./cmd/seed --users 5000 --poems 100000 --reset` against local Docker Postgres and record elapsed duration (target `< 60s`) + row counts.
- **Final gate command:**
  - `GOFLAGS='-p=2' make check` (per `specs/lessons.md` Windows `-race` memory rule) covering `golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`.
- **Runtime / Browser MCP check:** Not warranted — M2-3a is a pure Go CLI + `testcontainers-go` slice with zero HTTP/UI surface. Eligible for `/spec-build --closeout`.
