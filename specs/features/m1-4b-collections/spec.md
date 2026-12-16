# M1-4b — Collections (Chapbooks) API & Web UI

## 1. Assumptions, Requirements & Non-Goals

### Assumptions
- Collections live inside `apps/api/internal/poems/` (`collections.go`, `collections_handler.go`, `collections_test.go`) and `apps/api/db/queries/collections.sql` per `specs/architecture.md`, reusing `PoemDTO`, `PoemAuthorDTO`, `PaginationDTO`, cursor helpers, and batch hashtag loading.
- No SQL migration is required: `collections`, `collection_poems`, `idx_collections_owner`, and `idx_collection_poems_added` already exist in `000001_init.up.sql`, and M1-4a already decrements `collections.poems_count` on `DELETE /poems/{poemId}`.
- Curated chapbooks allow adding any published, non-hidden poem from an active, non-blocked poet (own or others').
- If a collected poem is later unpublished, archived, hidden, or its author is blocked/suspended, `collection_poems` remains intact and `GET /collections/{collectionId}` filters it out on read (re-publishing restores visibility without altering M1-4a unpublish/archive transactions; `poems_count` tracks stored entries atomically on add/remove/delete).
- Before M1-4c (`/p/:poemId` & `/write`) lands, the owner adds poems via an "Add poem" modal containing both an own-published-poems picker (`GET /poems/mine?status=published`) and a Poem ID input, and collection poem cards use an inline excerpt + `"Read full poem"` expand toggle instead of dead `/p/:poemId` links.

### Requirements

| ID | Requirement & Measurable Pass/Fail Criteria |
| --- | --- |
| **R1** | `POST /api/v1/collections` (`VerifiedAuth`, `201`): validates trimmed `name` (1–80 runes), `description` (0–300 runes), and optional `isPublic` (default `true`). Locks owner's `users` row (`FOR UPDATE`) inside the transaction before counting existing collections; returns `403 EMAIL_NOT_VERIFIED` if unverified and `422 VALIDATION_ERROR` (`fields.collections`) once owner already has 50 collections (verified safe under parallel requests). Creates UUIDv7 row and returns `{ data: CollectionDTO }`. |
| **R2** | `GET /api/v1/users/{username}/collections` (`OptionalAuth`, `200`, `RateLimitRead`): resolves trimmed lowercase username; returns `404 NOT_FOUND` if user missing, `status != 'active'`, or bidirectionally blocked with viewer. Owner sees both public and private collections; guests and other users see `is_public = TRUE` only. Keyset cursor pagination (`limit` 1–50, default 20; invalid cursor -> `400`, invalid limit -> `422`) ordered by `created_at DESC, id DESC`. |
| **R3** | `GET /api/v1/collections/{collectionId}` (`OptionalAuth`, `200`, `RateLimitRead`): invalid UUID -> `400 BAD_REQUEST`. Returns `404 NOT_FOUND` if collection missing, owner suspended, viewer bidirectionally blocked with owner, or (`!is_public` and viewer != owner). Returns `{ data: { collection: CollectionDTO, poems: PoemDTO[] }, pagination: PaginationDTO }` with poems ordered by `added_at DESC, poem_id DESC`, excluding poems where `status != 'published'`, `is_hidden = TRUE`, author suspended, or author bidirectionally blocked with viewer. Batch-loads hashtags and viewer engagement flags (`isFollowing`, `isLiked`, `isReposted`). |
| **R4** | `PATCH /api/v1/collections/{collectionId}` (`Auth`, `200`): invalid UUID -> `400`; missing -> `404`; non-owner -> `403 FORBIDDEN`. Partial update of `name`, `description`, `isPublic` (omitted fields retain current values; provided fields validated with R1 rules; empty update payload with all fields nil -> `422 VALIDATION_ERROR`). Returns `{ data: CollectionDTO }`. |
| **R5** | `DELETE /api/v1/collections/{collectionId}` (`Auth`, `204`): invalid UUID -> `400`; missing -> `404`; non-owner -> `403 FORBIDDEN`. Deletes collection and cascades `collection_poems`. |
| **R6** | `POST /api/v1/collections/{collectionId}/poems` (`Auth`, `200`): invalid `collectionId` -> `400`; invalid `poemId` in body -> `422 VALIDATION_ERROR` (`fields.poemId`). Locks collection (`FOR UPDATE`): missing -> `404`, non-owner -> `403 FORBIDDEN`. Validates target poem exists, `status = 'published'`, `is_hidden = FALSE`, author `status = 'active'`, and no bidirectional block between actor and poem author (otherwise `404 NOT_FOUND`). Executes `INSERT ... ON CONFLICT DO NOTHING RETURNING 1` and increments `collections.poems_count` only when 1 row was inserted. Returns `{ data: { collectionId, poemId, inCollection: true, poemsCount } }`. |
| **R7** | `DELETE /api/v1/collections/{collectionId}/poems/{poemId}` (`Auth`, `200`): invalid UUIDs -> `400`. Locks collection (`FOR UPDATE`): missing -> `404`, non-owner -> `403 FORBIDDEN`. Executes `DELETE ... RETURNING 1` and decrements `collections.poems_count` (`GREATEST(poems_count - 1, 0)`) only when 1 row was deleted. Idempotent when poem is not in collection. Returns `{ data: { collectionId, poemId, inCollection: false, poemsCount } }`. |
| **R8** | Contract & client sync: `make gen` regenerates `apps/api/internal/db/`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`, and `packages/api-client/src/index.ts` exports `Collection`, `CollectionOwner`, `CollectionDetail`, `CollectionPoemStatus`, and `Poem` aliases. |
| **R9** | Profile `Collections` tab (`/u/:username`): replaces placeholder in `ProfilePage.tsx` with `ProfileCollectionsTab` backed by `GET /api/v1/users/{username}/collections` (`useInfiniteQuery` + "Load more"). Implements all 4 states (loading skeleton, populated cards with `Private` badge for owner's private chapbooks, empty state with owner CTA vs visitor copy, error + Retry). Includes owner-only "New collection" form (disabled with verify-email hint when `!user.emailVerified`; navigates to `/collections/:id` on `201`). |
| **R10** | Collection detail page (`/collections/:collectionId`): implements 4 UI states + dedicated `404` card. Renders header (title, `Private` badge, description, owner link `/u/:username`, poem count), paginated poem list (`Load more`), and per-poem cards with `lang`/`dir`/`bidi-plaintext`, `white-space: pre-wrap`, author link `/u/:username`, hashtags, and 6-line excerpt with `"Read full poem"` / `"Show less"` expand toggle (`aria-expanded`). Owner sees `Add poem` modal (own published poems picker via `GET /poems/mine?status=published` + secondary Poem ID input), `Edit` modal (`PATCH`), `Delete` confirmation (`DELETE` -> navigate to `/u/:username`), and per-poem `Remove` button (`DELETE .../poems/{poemId}`). Uses semantic tokens from `apps/web/src/index.css` only and meets `>= 44px` touch target / keyboard modal accessibility floor. |

### Non-Goals
- Profile `Poems` tab, poem editor (`/write`), poem reader (`/p/:poemId`), `@fontsource` fonts, and Share Card (M1-4c).
- Custom drag-and-drop reordering of collection poems (ordered strictly by `added_at DESC, poem_id DESC`).
- "Save to collection" menu on feed/poem cards (M1-4c / M1-6b).
- PDF/print chapbook export (`docs/DEFERRED.md`).

---

## 2. Ordered Implementation Plan

1. **SQL Queries (`apps/api/db/queries/collections.sql`)**
   - Add `sqlc` queries: `LockUserForCollectionCreate`, `CountUserCollections`, `CreateCollection`, `GetCollectionByIDForUpdate`, `GetCollectionDetailHeaderByID`, `UpdateCollectionFields`, `DeleteCollectionByID`, `ListUserCollections`, `GetPoemForCollectionAdd`, `AddPoemToCollection`, `IncrementCollectionPoemsCount`, `RemovePoemFromCollection`, `DecrementCollectionPoemsCount`, `ListCollectionPoems`.
2. **Backend Service & DTOs (`apps/api/internal/poems/collections.go`)**
   - Define `CollectionOwnerDTO`, `CollectionDTO`, `CollectionDetailDTO`, `CollectionListResult`, `CollectionDetailResult`, `CollectionPoemStatusDTO`, `CreateCollectionInput`, `UpdateCollectionInput`, `ListCollectionsInput`.
   - Implement `CreateCollection`, `ListUserCollections`, `GetCollection`, `UpdateCollection`, `DeleteCollection`, `AddPoemToCollection`, `RemovePoemFromCollection` with input normalization/validation, transactional locking, atomic counters, and block/suspension/privacy enforcement.
3. **Backend HTTP Routes (`apps/api/internal/poems/collections_handler.go`, `apps/api/internal/poems/handler.go`)**
   - Register all 7 Huma v2 operations in `registerCollectionRoutes` and invoke it from `poems.RegisterRoutes` in `handler.go`.
   - Use `auth.RequireVerifiedAuth` for `POST /collections`, `auth.RequireAuth` for `PATCH`/`DELETE`/poem add-remove, and `auth.OptionalAuth` + `platform.RateLimitRead` for `GET` endpoints.
4. **Codegen & Shared Client (`Makefile` `make gen`, `packages/api-client/src/index.ts`)**
   - Run `make gen` to regenerate `apps/api/internal/db/*`, `apps/api/openapi.yaml`, and `packages/api-client/src/schema.d.ts`.
   - Export `Poem`, `CollectionOwner`, `Collection`, `CollectionDetail`, and `CollectionPoemStatus` types in `packages/api-client/src/index.ts`.
5. **Backend Integration Tests (`apps/api/internal/poems/collections_test.go`)**
   - `testcontainers-go` Postgres tests verifying: create validation & `EMAIL_NOT_VERIFIED`; 50-collection limit including concurrent creates at 49; public/private list & detail visibility; bidirectional block & suspended owner `404`; `PATCH`/`DELETE` owner-only `403` IDOR; add poem rejections (draft/archived/hidden/blocked/suspended -> `404`); idempotent add/remove & parallel add/remove counter accuracy; filtering unpublished/hidden/blocked poems on read; cursor pagination stability.
6. **Web UI — Profile Tab & Collection Page**
   - New `apps/web/src/features/collections/ProfileCollectionsTab.tsx`: live collections list (`useInfiniteQuery`), 4 UI states, owner "New collection" form + unverified-email guard.
   - New `apps/web/src/features/collections/CollectionPage.tsx`: `/collections/:collectionId` view, 4 UI states + 404, expandable multilingual poem cards (`lang`/`dir`/`bidi-plaintext`), owner Edit/Delete/Remove controls, and Add Poem modal (own published poems picker + Poem ID input).
   - Edit `apps/web/src/features/profile/ProfilePage.tsx`: mount `ProfileCollectionsTab` in the `collections` tab panel.
   - Edit `apps/web/src/App.tsx`: register `<Route path="/collections/:collectionId" element={<CollectionPage />} />`.
7. **Web Tests (`apps/web/src/features/collections/collections.test.tsx`)**
   - Vitest + RTL tests covering: Profile Collections tab (loading, populated, empty owner/visitor, error+retry, private badge, create collection + unverified disabled state + 422 limit error); `/collections/:collectionId` (loading, 404, error+retry, empty, populated with RTL `lang`/`dir` & 6-line excerpt expand/collapse, owner Edit/Delete/Remove, Add poem via own-poems picker and via Poem ID input).
8. **Authoritative Spec / Map Updates**
   - No changes needed to `specs/data-model.md`, `specs/architecture.md`, `specs/api-contract.md`, `specs/ui-ux.md`, or `specs/codebase-map.md` (all tables, routes, and top-level folders already match).

---

## 3. Verification Checklist

- **Targeted API iteration:** `go test -race ./internal/poems/...`
- **Codegen sync:** `make gen` (verify `sqlc`, `openapi.yaml`, and `packages/api-client` compile cleanly with no drift)
- **Targeted Web iteration:** `pnpm --filter web test`
- **Final automated gate:** `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `typecheck`, `vitest`, `pnpm audit`)
- **Runtime / MCP smoke check:** **Warranted** (new route `/collections/:collectionId`, Profile Collections tab, owner modals, and live auth-gated mutations). After `make up`, verify directly via `chrome-devtools-mcp`:
  1. Sign in as a verified user with at least one published poem; open `/u/:username` -> `Collections` tab -> create a chapbook -> lands on `/collections/:collectionId`.
  2. Open `Add poem` modal -> add poem from own published list -> verify poem renders with correct `lang`/`dir` and inline expand toggle -> remove poem and verify count decrements.
  3. Toggle chapbook to Private via `Edit` -> verify `Private` badge for owner and `404` when viewed logged-out -> delete chapbook and verify redirect to `/u/:username`.
  4. Confirm zero console errors and zero unexpected 4xx/5xx network responses.
- **Minimal manual checks:** None beyond the MCP smoke check (standard desktop/mobile visual spot-check of Ink & Parchment tokens on `/collections/:collectionId`).
