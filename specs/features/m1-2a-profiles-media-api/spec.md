# M1-2a — Profiles, Language Preferences & Presigned Media API

> Branch: `feat/m1-2a-profiles-media-api` | Roadmap slice: `M1-2a`
> Decisions locked: `1A` (`avatarUrl`/`coverUrl` on `auth.PrivateUserDTO`), `2A` (optional `S3_PRESIGN_ENDPOINT`), `3A` (`influences` max 10 / 1–50 runes, optional `interfaceLanguage`, `404` for non-owner confirm).

## 1. Requirements & Non-Goals

### Functional & Security Requirements

| ID | Endpoint / Component | Auth / Rate | Measurable Pass/Fail Criteria |
| --- | --- | --- | --- |
| **R1** | `GET /api/v1/users/{username}` | `OptionalAuth` · Feed/Search (`60/1m` user or IP) | Lookup normalizes `username` to lowercase. Returns `200` with `PublicProfileDTO` (`id`, `username`, `displayName`, `bio`, `location`, `influences`, `avatarUrl`, `coverUrl`, `primaryLanguage`, `selectedLanguages`, `followersCount`, `followingCount`, `poemsCount`, `isFollowing`, `createdAt`). Never returns `email`, `passwordHash`, `role`, `theme`, `interfaceLanguage`, or `emailVerified`. `isFollowing` is `true` iff viewer is authenticated, `viewer != target`, and a `follows` row exists. Returns `404 NOT_FOUND` when target does not exist, has `status = 'suspended'`, or a bidirectional `blocks` row exists between viewer and target. |
| **R2** | `PATCH /api/v1/users/me` | `Auth` | Partial JSON update accepting optional pointers: `displayName`, `bio`, `location`, `influences`, `theme`. Trims strings; validates rune lengths (`displayName` 1–60, `bio` 0–300, `location` 0–100), `theme ∈ {light, dark, system}`, `influences` (max 10 entries; each trimmed 1–50 runes; case-insensitive dedupe preserving first casing). Empty body is a `200` no-op returning current profile. Any invalid field returns `422 VALIDATION_ERROR` with `fields` map. Never binds `role`, `status`, `emailVerified`, or social counters. Returns `200` with `PrivateUserDTO` (including `avatarUrl`/`coverUrl`). |
| **R3** | `PATCH /api/v1/users/me/username` | `Auth` | Accepts `{ "username": "..." }`. Trims & lowercases input; rejects values not matching `^[a-z0-9_]{3,30}$` with `422 VALIDATION_ERROR` (`fields.username`). Same as current username returns idempotent `200`. Unique constraint violation (`idx_users_username_unique`) returns `409 USERNAME_TAKEN`. Returns `200` with updated `PrivateUserDTO`. |
| **R4** | `PUT /api/v1/users/me/languages` | `Auth` | Accepts `{ "interfaceLanguage"?, "primaryLanguage", "selectedLanguages" }`. Normalizes codes to trimmed lowercase; deduplicates `selectedLanguages` preserving order. Validates `len(selectedLanguages) ∈ [1, 5]`, `primaryLanguage ∈ selectedLanguages`, and every supplied code (`selectedLanguages` + optional `interfaceLanguage`) exists with `is_active = TRUE` in `languages`. Omitted/empty `interfaceLanguage` retains current DB value. Failures return `422 VALIDATION_ERROR` with `fields` map. Persists atomically and returns `200` with updated `PrivateUserDTO`. |
| **R5** | `POST /api/v1/media/presign` | `Auth` | Accepts `{ "purpose", "contentType", "sizeBytes" }`. Validates `purpose ∈ {avatar, cover}`, `contentType ∈ {image/jpeg, image/png, image/webp}`, and `sizeBytes` (`1..2097152` for `avatar`; `1..5242880` for `cover`), else `422 VALIDATION_ERROR`. Generates UUIDv7 `mediaId` and `storage_key = users/{userId}/{purpose}/{mediaId}.{ext}` (`jpg`/`png`/`webp`). Inserts `media_assets` (`status = 'pending'`) and signs a 5-minute S3 `PUT` URL via `S3Client.PresignPutObject` (using `S3_PRESIGN_ENDPOINT` when set, else `S3_ENDPOINT`). Returns `201` with `{ mediaId, uploadUrl, method: "PUT", headers: { "Content-Type": contentType }, expiresIn: 300 }`. |
| **R6** | `POST /api/v1/media/{mediaId}/confirm` | `Auth` (owner-only) | Invalid UUID returns `400 BAD_REQUEST`. Missing `mediaId` or `owner_id != actorID` or `status = 'deleted'` returns `404 NOT_FOUND`. Already `status = 'active'` returns idempotent `200` with `ConfirmedMediaDTO`. For `status = 'pending'`: fetches bytes `0..511` via `S3Client.GetObjectRange` (missing S3 object -> `422 VALIDATION_ERROR`). Verifies real magic bytes (`image/jpeg`, `image/png`, or `RIFF....WEBP` `image/webp`) match declared `media_assets.mime_type`. On mismatch/invalid bytes: calls `S3Client.DeleteObject`, marks row `status = 'deleted'`, returns `422 VALIDATION_ERROR`. On valid match: inside a single SQL transaction (`SELECT ... FOR UPDATE` on `media_assets`), marks asset `status = 'active', confirmed_at = NOW()`, reads user's previous `avatar_media_id`/`cover_media_id`, updates user's pointer to `mediaId` (`updated_at = NOW()`), marks replaced asset `status = 'deleted'` (if any & distinct), commits, and enqueues async `media:delete_keys` for the replaced storage key. Returns `200` with `ConfirmedMediaDTO` (`mediaId`, `purpose`, `url`, `mimeType`, `sizeBytes`, `confirmedAt`). |
| **R7** | Auth DTO media parity (`1A`) | `Auth` / `/auth/*` | `auth.PrivateUserDTO` gains nullable `avatarUrl` (`*string`) and `coverUrl` (`*string`), resolved from `S3_PUBLIC_BASE_URL` + active `media_assets.storage_key` whenever `avatar_media_id` or `cover_media_id` is non-null (zero extra query when both are null). |
| **R8** | Daily `asynq` orphan media cleanup | Worker cron | `cmd/worker` connects `pgxpool` and runs `asynq.Scheduler` (`0 3 * * *` UTC -> `media:cleanup_orphans`) alongside `asynq.Server`. Handler loops in batches (`LIMIT 100`, capped per run at e.g. 20 batches) selecting `media_assets` where `(status = 'pending' AND created_at < NOW() - INTERVAL '1 hour') OR status = 'deleted'`, deletes each S3 key (treating S3 `NoSuchKey`/`404` as already deleted), and hard-deletes cleaned DB rows only when S3 deletion succeeded. Active rows and `< 1h` pending rows are untouched. |
| **R9** | Contract & quality gate | CI / Local | `make gen` syncs `internal/db`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`. `make check` passes cleanly with real Postgres + Redis `testcontainers-go` tests covering R1–R8. |

### Non-Goals
- Web UI shell, `/u/:username`, `/settings` pages (`M1-2b`).
- `GET /users/{username}/poems`, `/followers`, `/following` (`M1-4a` / `M1-5a`).
- Server-side image resizing, re-encoding, or EXIF stripping.
- `DELETE /users/me` (already implemented in `M1-1b`).
- Anything in `docs/DEFERRED.md`.

---

## 2. Ordered Implementation Plan

1. **Platform S3 presign endpoint & worker task wiring:**
   - `apps/api/internal/platform/config.go`: Add optional `S3PresignEndpoint string` (`S3_PRESIGN_ENDPOINT`, validated as `http(s)` URL if non-empty); keep `S3PublicBaseURL` wired into `Config`.
   - `apps/api/internal/platform/s3.go`: Update `NewS3Client` so `presigner` uses `cfg.S3PresignEndpoint` when set (with path-style addressing), while `client` continues using `cfg.S3Endpoint` for `GetObjectRange`/`DeleteObject`; treat `NoSuchKey` / `404` on `DeleteObject` cleanly (or expose `IsS3NotFound(err)` helper for orphan cleanup and `GetObjectRange` missing-object detection).
   - `apps/api/internal/platform/tasks.go`: Add `TaskTypeMediaCleanupOrphans = "media:cleanup_orphans"` and accept an optional `OrphanMediaCleaner` (`func(ctx context.Context) (int, error)`) in `NewWorkerMux` (or via `WorkerHandlers` struct) so `platform` stays decoupled from `internal/users`.
   - `.env.example`, `docker-compose.yml` (`api` service: `S3_PRESIGN_ENDPOINT: ${S3_PRESIGN_ENDPOINT:-http://localhost:9000}`), and `specs/architecture.md`: Document optional `S3_PRESIGN_ENDPOINT`.

2. **SQL queries (`sqlc`):**
   - Create `apps/api/db/queries/users.sql`:
     - `GetPublicProfileByUsername`: `SELECT` active user + LEFT JOIN active `media_assets` for `avatar_storage_key` & `cover_storage_key` + `is_following` (`EXISTS` on `follows`) + `is_blocked` (`EXISTS` bidirectional `blocks`).
     - `GetUserWithMediaByID`: user row + active `avatar_storage_key` / `cover_storage_key` (for `/users/me*` responses).
     - `UpdateUserProfile`: updates `display_name`, `bio`, `location`, `influences`, `theme`, `updated_at = NOW()` by `id`.
     - `UpdateUserUsername`: updates `username`, `updated_at = NOW()` by `id`.
     - `UpdateUserLanguages`: updates `interface_language`, `primary_language`, `selected_languages`, `updated_at = NOW()` by `id`.
     - `CreateMediaAsset`, `GetMediaAssetByIDForUpdate`, `ConfirmMediaAsset` (`status = 'active', confirmed_at = $2`), `MarkMediaAssetDeleted` (`status = 'deleted'`), `SetUserAvatarMedia`, `SetUserCoverMedia`, `ListOrphanMediaAssets` (`(status = 'pending' AND created_at < $1) OR status = 'deleted' ORDER BY created_at ASC LIMIT $2`), `DeleteMediaAssetsByIDs`.
   - Modify `apps/api/db/queries/auth.sql`: Add `ListActiveMediaStorageKeysByIDs` (`SELECT id, storage_key FROM media_assets WHERE id = ANY($1::uuid[]) AND status = 'active'`) for R7.

3. **Auth media URL parity (`1A`):**
   - Modify `apps/api/internal/auth/service.go`: Add `AvatarURL *string` and `CoverURL *string` to `PrivateUserDTO`, add `WithMediaPublicBaseURL(baseURL string)` on `auth.Service`, and resolve active media URLs via `ListActiveMediaStorageKeysByIDs` only when `AvatarMediaID.Valid || CoverMediaID.Valid`.
   - Update `apps/api/internal/auth/auth_test.go` (if needed for new nullable fields).

4. **Users & media domain module:**
   - Create `apps/api/internal/users/service.go`:
     - `Service` (`pool`, `queries`, `s3`, `enqueuer`, `s3PublicBaseURL`, `logger`, injectable `now`).
     - DTOs: `PublicProfileDTO`, `PresignMediaDTO`, `ConfirmedMediaDTO`, reuse `auth.PrivateUserDTO` (or matching `PrivateProfileDTO` alias) for `/users/me*`.
     - Pure helpers: `detectVerifiedImageMIME(header []byte)` (checks JPEG `FF D8 FF`, PNG `89 50 4E 47 0D 0A 1A 0A`, WebP `RIFF....WEBP` + `http.DetectContentType`), `normalizeInfluences`, `buildMediaURL`, `validateProfileUpdate`, `validateLanguagesUpdate`, `validatePresignInput`.
     - Methods: `GetPublicProfile`, `UpdateProfile`, `UpdateUsername`, `UpdateLanguages`, `PresignMedia`, `ConfirmMedia`, `CleanupOrphanMedia`.
   - Create `apps/api/internal/users/handler.go`:
     - `RegisterRoutes(v1 *huma.Group, svc *Service, authSvc *auth.Service, rl *platform.RateLimiter)` registering all 6 endpoints with exact Huma status codes (`200`/`201`), tags (`Users`, `Media`), and middleware (`auth.OptionalAuth` + `Feed/Search` rate limit on `GET /users/{username}`; `auth.RequireAuth` on self/media routes).

5. **API & Worker entrypoints + codegen + docs:**
   - Modify `apps/api/cmd/api/main.go`: Pass `s3Client` and `cfg.S3PublicBaseURL` into `authSvc` & `usersSvc`; register `users.RegisterRoutes` in both runtime `RegisterV1` and `exportOpenAPI`.
   - Modify `apps/api/cmd/worker/main.go`: Connect `pgxpool` + `db.New(pool)`, construct `users.NewOrphanMediaCleaner(queries, s3Client, logger)`, register handler on `NewWorkerMux`, start `asynq.Scheduler` (`0 3 * * *` -> `TaskTypeMediaCleanupOrphans`) alongside `asynq.Server`, and shut both down cleanly on signal.
   - Run `make gen` (`sqlc` + `--export-openapi` -> `packages/api-client`).
   - Update `specs/codebase-map.md` to list `internal/users/` under `apps/api/`.

---

## 3. Verification Checklist

### Unit Tests (`apps/api/internal/users/users_test.go`, `internal/platform/*_test.go`)
- [ ] `detectVerifiedImageMIME`: accepts real JPEG, PNG, WebP headers; rejects HTML, SVG, GIF, plain text, empty bytes, truncated WebP, and MIME-spoofed bytes (e.g., PNG bytes with declared `image/jpeg`).
- [ ] Validation helpers: rune length boundaries (`displayName` 1/60/61, `bio` 300/301, `location` 100/101), `influences` max 10 + case-insensitive dedupe + 50-rune cap, `theme` enum, `username` regex, `sizeBytes` avatar (2 MiB) & cover (5 MiB) boundaries.
- [ ] `Config` & `NewS3Client`: `S3_PRESIGN_ENDPOINT` overrides presign host while keeping `S3_ENDPOINT` for `GetObjectRange`/`DeleteObject`; invalid URL fails config validation.

### Integration Tests (`testcontainers-go` Postgres + Redis + in-memory fake `S3Client` & `TaskEnqueuer`)
- [ ] `GET /users/{username}`: guest & authed responses omit `email`/`passwordHash`; `isFollowing` toggles accurately; returns `404` for nonexistent, `suspended`, blocker->blocked, and blocked->blocker directions.
- [ ] `PATCH /users/me`: partial updates (`theme` only vs full profile), validation `422` with `fields`, unauthenticated `401`.
- [ ] `PATCH /users/me/username`: updates handle, idempotent same-username `200`, collision returns `409 USERNAME_TAKEN`, invalid format returns `422`.
- [ ] `PUT /users/me/languages`: updates all 3 fields, preserves `interfaceLanguage` when omitted, rejects inactive language or `primaryLanguage ∉ selectedLanguages` or `> 5` languages with `422`.
- [ ] `POST /media/presign` & `POST /media/{mediaId}/confirm`:
  - Happy path for avatar & cover: returns `201` presign, verifies 512B magic bytes, marks `active`, binds user FK, returns public `url`, and exposes `avatarUrl`/`coverUrl` on both `GET /users/{username}` and `GET /auth/me`.
  - Replacement path: confirming a second avatar marks the first `deleted` and enqueues `media:delete_keys` for the old S3 key.
  - Spoofed/corrupt bytes: returns `422`, immediately calls `S3Client.DeleteObject`, marks DB row `deleted`, leaves user's previous avatar untouched.
  - Missing S3 object: returns `422`.
  - IDOR: User B confirming User A's `mediaId` returns `404 NOT_FOUND` and leaves User A's asset untouched.
  - Idempotent re-confirm on already-`active` asset returns `200`.
- [ ] `CleanupOrphanMedia` + worker mux (`media:cleanup_orphans`): purges `pending` rows `> 1h` old and `deleted` rows (including when S3 returns `NoSuchKey`), preserves `active` rows and `< 1h` `pending` rows, retains DB row if S3 delete fails with transient error.

### Final Automated Gate
- [ ] `make gen` completes with zero errors and synced `openapi.yaml` + `packages/api-client/src/schema.d.ts`.
- [ ] `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web biome/typecheck/test, `pnpm audit`) exits `0`.
