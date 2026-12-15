# M0-2 — PostgreSQL 16 Schema, Migrations & `sqlc`

- **Roadmap Slice:** M0-2 (Milestone 0)
- **Branch:** `feat/m0-2-schema-migrations-sqlc`
- **Authoritative Sources:** `specs/data-model.md`, `specs/architecture.md`, `specs/lessons.md`
- **Approved Decisions:**
  - `sqlc` generated package path: `apps/api/internal/db`
  - Forward-only migrations (`000001_init.up.sql` only)
  - Approved locked-stack Go deps (`pgx/v5`, `google/uuid`, `golang-migrate/v4`, `testcontainers-go` + `modules/postgres`) and `Makefile` `gen` update

---

## 1. Requirements & Non-Goals

### Requirements

| ID | Requirement | Measurable Pass/Fail Criteria |
| --- | --- | --- |
| **R1** | **Full Schema Parity** | `apps/api/db/migrations/000001_init.up.sql` creates both extensions (`pgcrypto`, `pg_trgm`), all 22 tables, all CHECK/FK/UNIQUE constraints, circular `users <-> media_assets` FKs, `poems.search_vector` (`GENERATED ALWAYS AS (to_tsvector('simple', search_text)) STORED`), all 35 custom indexes, and the 5 seeded `languages` rows (`en`, `ur`, `tr`, `bn`, `ar`) matching `specs/data-model.md` verbatim. |
| **R2** | **Idempotent Programmatic Migrations** | `apps/api/db/migrate.go` embeds `migrations/*.sql` via `//go:embed` and exposes `MigrateUp(ctx context.Context, databaseURL string) error` using `golang-migrate/migrate/v4` (`source/iofs` + `database/pgx/v5`). First run applies schema cleanly; repeated runs treat `migrate.ErrNoChange` as `nil` and return zero errors; closes DB/migrator resources cleanly. |
| **R3** | **`sqlc` Config & Codegen (`make gen`)** | `apps/api/sqlc.yaml` (`version: "2"`, `engine: postgresql`, `sql_package: pgx/v5`, `emit_interface: true`, `emit_empty_slices: true`, `uuid` -> `google/uuid.UUID`/`NullUUID`, `timestamptz` -> `time.Time`/`*time.Time`) compiles `apps/api/db/queries/languages.sql` (`ListActiveLanguages`, `GetLanguageByCode`) into `apps/api/internal/db/`. Running `make gen` exits `0` with zero warnings and deterministic output. |
| **R4** | **`testcontainers-go` Verification** | `apps/api/db/migrate_test.go` spins up `postgres:16-alpine` via `testcontainers-go` and asserts: (a) `MigrateUp` succeeds and is idempotent; (b) `pgcrypto` + `pg_trgm` extensions exist; (c) all 22 tables and all 35 named indexes exist in `pg_catalog`; (d) `sqlc` `ListActiveLanguages` returns the exact 5 rows in `sort_order` (`en`, `ur`, `tr`, `bn`, `ar`) and `GetLanguageByCode` fetches a single row; (e) constraints enforce lowercase email, username regex, `primary_language = ANY(selected_languages)`, avatar `<= 2MB` vs cover `<= 5MB`, `users.avatar_media_id` `ON DELETE SET NULL`, `poems.published_at` required when published, `language NOT IN secondary_languages`, self-follow/self-block rejection, `comments.author_id` `ON DELETE SET NULL`, and `poems.search_vector` FTS + `pg_trgm` `%` matching. |
| **R5** | **Quality & Security Gates** | `golangci-lint run`, `govulncheck ./...`, `go test ./...` (with `-race` in CGO/CI environment per `specs/lessons.md`), and Web checks (`make check`) pass with zero skipped tests, zero weakened assertions, and zero lint suppressions. |

### Non-Goals
- No `internal/platform` (`config`, `db` pool, `redis`, `s3`, `mail`, `apperror`), HTTP endpoints, `/healthz`, `/readyz`, `GET /api/v1/languages`, `--export-openapi`, or Web SPA changes (all M0-3).
- No down-migration SQL files (forward-only expand-and-contract per `specs/data-model.md` and `specs/architecture.md`).
- No domain SQL queries beyond `languages.sql` (added per vertical slice in M1).
- No synthetic benchmark data or `cmd/seed` implementation (M2).
- Zero items from `docs/DEFERRED.md`.

---

## 2. Ordered Implementation Plan

1. **Add Go Dependencies (`apps/api/go.mod`, `apps/api/go.sum`):**
   - Add `github.com/jackc/pgx/v5`, `github.com/google/uuid`, `github.com/golang-migrate/migrate/v4`, `github.com/testcontainers/testcontainers-go`, and `github.com/testcontainers/testcontainers-go/modules/postgres`.
2. **Create Baseline Migration (`apps/api/db/migrations/000001_init.up.sql`):**
   - Implement exact SQL from `specs/data-model.md` Sections 2–6:
     - Extensions: `pgcrypto`, `pg_trgm`.
     - 22 tables: `languages`, `users`, `media_assets` (+ `ALTER TABLE users` FKs), `refresh_tokens`, `auth_tokens`, `poems`, `hashtags`, `poem_hashtags`, `collections`, `collection_poems`, `follows`, `blocks`, `poem_likes`, `reposts`, `comments`, `comment_likes`, `notifications`, `notification_preferences`, `ai_jobs`, `poem_ai_analyses`, `reports`, `admin_audit_logs`.
     - All 35 named indexes (`idx_*`) and 5 `languages` seed rows.
3. **Create Migration Runner (`apps/api/db/migrate.go`):**
   - Embed `migrations/*.sql` (`//go:embed migrations/*.sql`).
   - Implement `MigrateUp(ctx context.Context, databaseURL string) error` using `pgx/v5/stdlib`, `migrate/v4/source/iofs`, and `migrate/v4/database/pgx/v5`; check `ctx` via `PingContext`, run `m.Up()`, ignore `migrate.ErrNoChange`, close resources with proper error handling.
4. **Add Starter `sqlc` Queries & Config (`apps/api/db/queries/languages.sql`, `apps/api/sqlc.yaml`):**
   - `languages.sql`:
     - `-- name: ListActiveLanguages :many` (`SELECT code, name, native_name, direction, is_active, sort_order FROM languages WHERE is_active = TRUE ORDER BY sort_order ASC, code ASC;`)
     - `-- name: GetLanguageByCode :one` (`SELECT code, name, native_name, direction, is_active, sort_order FROM languages WHERE code = $1;`)
   - `sqlc.yaml`: configure `pgx/v5`, output to `internal/db` (`package: db`), `emit_interface: true`, `emit_empty_slices: true`, and `uuid`/`timestamptz` Go type overrides.
5. **Update `Makefile` & Run `make gen`:**
   - Replace M0-2 stub in `Makefile` `gen` target with `cd apps/api && sqlc generate` (keeping the M0-3 OpenAPI reminder echo).
   - Run `make gen` to generate `apps/api/internal/db/` (`db.go`, `models.go`, `querier.go`, `languages.sql.go`).
6. **Add Integration Tests (`apps/api/db/migrate_test.go`):**
   - Single shared `postgres:16-alpine` container per test run (fast, clean teardown via `t.Cleanup`).
   - Subtests covering R4(a)–(e): migration idempotency, extensions, exact 22-table check, exact 35-index check, `sqlc` `ListActiveLanguages`/`GetLanguageByCode` round-trip, and constraint/FK/FTS/trigram assertions (isolated per subtest via rolled-back transactions or unique UUIDv7 rows).
7. **Update Specs (`specs/codebase-map.md`, `specs/roadmap.md`):**
   - Update `specs/codebase-map.md` `Go API & Worker` row with `sqlc.yaml`, `db/migrations/`, `db/queries/`, `internal/db/`.
   - Mark **M0-2** `[x]` in `specs/roadmap.md` once all verification checks pass.

---

## 3. Verification Checklist

### Automated Tests & Commands
- [ ] `make gen` exits `0` and produces clean diff in `apps/api/internal/db/`.
- [ ] `cd apps/api && golangci-lint run` exits `0` with zero warnings.
- [ ] `cd apps/api && govulncheck ./...` exits `0` with zero vulnerabilities.
- [ ] `cd apps/api && go test -v ./...` (and `go test -race ./...` if CGO/`gcc` available, or via Linux Docker container) passes all `testcontainers-go` migration, schema, index, constraint, FTS/trigram, and `sqlc` subtests.
- [ ] `make check` Web gates (`biome check`, `typecheck`, `test`, `pnpm audit --audit-level=high`) remain green.

### Manual Sanity Checks
- [ ] Confirm `000001_init.up.sql` contains zero fields or tables from `docs/DEFERRED.md` (no `authenticity_score`, payments, boosts, audio, live majlis, or `fa` language).
- [ ] Confirm `git diff` touches only planned M0-2 files.
