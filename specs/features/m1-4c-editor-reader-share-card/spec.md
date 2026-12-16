# M1-4c — Web RTL Editor, Poem Reader & Share Card

## 1. Assumptions, Requirements & Non-Goals

### Assumptions
- **Approved decisions (`1A`, `2A`, `3A`):**
  - Add stateless `POST /api/v1/poems/preview-prosody` (`Auth`, read rate-limited, zero DB writes) so `/write` displays real-time deterministic prosody before saving.
  - Populate `/u/:username` **Poems** tab (`GET /users/{username}/poems` with language filter + links to `/p/:poemId`), add a collapsible **"My Drafts & Poems"** drawer inside `/write` (`GET /poems/mine?status=draft|published|archived`), and link `CollectionPage` poem titles to `/p/:poemId` with a Share Card trigger.
  - Add 6 static `@fontsource/*` packages to `apps/web/package.json`: `@fontsource/playfair-display`, `@fontsource/manrope`, `@fontsource/newsreader`, `@fontsource/noto-nastaliq-urdu`, `@fontsource/amiri`, `@fontsource/noto-serif-bengali`.
- **Script direction & typography:** Selecting `language` defaults direction (`ur`/`ar` -> `rtl`; `en`/`tr`/`bn` -> `ltr`). The editor RTL/LTR toggle overrides textarea/title display direction for mixed-script drafting without mutating `language`. Poem text preserves line breaks and blank stanza lines verbatim (`white-space: pre-wrap`, `overflow-wrap: break-word`, `unicode-bidi: plaintext`, `max-w-[65ch]`, `1.25rem` stanza spacing).
- **Auth & email verification:** `/write` and `/write/:poemId` are wrapped in `RequireAuth`. Unverified users (`emailVerified === false`) can create/save/edit drafts (`Auth`), while Publish actions show an inline verification requirement notice (`VerifiedAuth` returns `403 EMAIL_NOT_VERIFIED`). When Publish returns `meta.addedLanguage`, refresh auth user state (`refreshUser`) and show a confirmation notice.
- **Share Card scope:** Enabled on `published` poems only (hidden for `draft` and `archived`). Rendered 100% client-side via HTML5 Canvas (`1080x1350` portrait 4:5 and `1200x630` landscape) with explicit `Parchment` / `Charcoal Ink` canvas palette constants in `apps/web/src/shared/poemCardCanvas.ts` so exports work regardless of current UI theme; all React UI components strictly use semantic Tailwind tokens from `apps/web/src/index.css`.

### Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | Self-hosted per-script webfonts | All 6 static `@fontsource/*` families (`Playfair Display`, `Manrope`, `Newsreader`, `Noto Nastaliq Urdu`, `Amiri`, `Noto Serif Bengali`) are imported in `apps/web/src/main.tsx` (regular + bold/semibold weights where applicable). Zero external font CDN requests occur in dev/build, and `document.fonts` resolves local font faces cleanly without Canvas CORS taint. |
| **R2** | Stateless live prosody preview API | `POST /api/v1/poems/preview-prosody` (`Auth`, read rate-limited `60/min`) accepts `{ language?: string, content: string }`, validates `content <= 15000` runes and `language` in `"" \| en \| ur \| tr \| bn \| ar` (`422 VALIDATION_ERROR` with `fields` otherwise), runs `prosody.Analyze(language, NormalizePoemContent(content))` with zero DB calls, and returns `200 { data: Result }`. OpenAPI (`openapi.yaml`), `packages/api-client`, and `specs/api-contract.md` are synced via `make gen`. |
| **R3** | Active shell navigation & routes | `AppShell` replaces disabled `Write (Soon)` with live `/write` `NavLink` in both desktop left rail and mobile bottom bar. `AppRoutes` mounts `/write` (`RequireAuth`), `/write/:poemId` (`RequireAuth`), and `/p/:poemId` (public/`OptionalAuth`). |
| **R4** | `/write` & `/write/:poemId` RTL editor | Distraction-free editor supporting: title (`1–120` chars with counter), body (`10–15000` chars with counter, `lang`/`dir`/per-script font class/`bidi-plaintext`), primary language select (`en`, `ur`, `tr`, `bn`, `ar`), RTL/LTR direction override toggle, up to 2 secondary language chips (excluding primary), up to 5 hashtags (comma/Enter input, stripped `#`, max 30 chars, deduped), debounced (`500ms`) script-detection suggestion chip (`POST /poems/detect-language`) with one-click `"Switch to <Lang>"` apply button, and Save Draft / Save Changes / Publish actions with inline `422` field errors and `meta.addedLanguage` toast/banner. Editing `/write/:poemId` loads the poem via `GET /poems/{poemId}` (4 states: loading, populated, 404/non-owner guard, error + retry) and patches via `PATCH /poems/{poemId}`. |
| **R5** | Draft protection (`sessionStorage` + `beforeunload`) | Unsaved edits auto-save to `sessionStorage` under `qafia:draft:new` or `qafia:draft:<poemId>` on change. Reloading with a differing backup shows an explicit **Restore draft / Discard backup** banner. Successful Create/Update/Publish clears the backup key. Navigating away / closing tab while dirty triggers a `beforeunload` warning. |
| **R6** | Live prosody preview in editor | Debounced (`600ms`) call to `POST /api/v1/poems/preview-prosody` while typing (`content.trim().length >= 10`) renders `ProsodyPanel` alongside the editor (showing line/stanza counts, rhyme scheme, form hint, language-specific Urdu `radif`/`qafiaStems`/`isMatla`, Turkish `hece` pattern/`caesura`/`redif`/`uyakStems`, Bengali `matra`, or Arabic M2 note) plus graceful loading/error fallback without blocking typing. |
| **R7** | My Drafts & Poems drawer in `/write` | Collapsible drawer/panel inside `/write` backed by `GET /api/v1/poems/mine?status=draft\|published\|archived` with status filter tabs, cursor `"Load more"`, 4 UI states, and links to edit (`/write/:poemId`) or view (`/p/:poemId`). |
| **R8** | `/p/:poemId` poem reader, Prosody panel & owner lifecycle | Public/`OptionalAuth` screen implementing all 4 UI states (Loading skeleton, Populated, 404/Unavailable, Error + Retry). Renders title, author header (`/u/:username`), status badge (for owner viewing draft/archived), publish date, language + secondary language badges, poem body rendered with exact stanza spacing (`1.25rem`), `max-w-[65ch]`, `lang`, `dir`, per-script font, `white-space: pre-wrap`, `bidi-plaintext`, hashtags, and `ProsodyPanel`. Owners see lifecycle actions: **Edit** (`/write/:poemId`), **Publish** (draft/archived, guarded if unverified), **Unpublish** (published -> draft), **Archive** (published -> archived), and **Delete** (confirmation modal -> `DELETE /poems/{poemId}` -> redirect to `/u/:username`). |
| **R9** | Client-side Canvas PNG Share Card | Accessible via **Share Card** button on published `/p/:poemId` (and published poem cards on Profile & Collections). Modal offers: aspect ratio toggle (`1080x1350` Portrait 4:5 vs `1200x630` Landscape), theme toggle (`Parchment` vs `Charcoal Ink`), excerpt line-range selector capped at 12 lines (defaults to full poem when `<= 12` lines, or first stanza / up to 12 lines when longer), live scaled canvas preview, and **Download PNG** button. Canvas renderer awaits `document.fonts.ready` + `document.fonts.load(...)` for the poem's script font, applies `ctx.direction = "rtl" \| "ltr"` and matching alignment, renders title, excerpt lines, poet display name & `@username`, and subtle `qafia` URL footer, and exports a clean PNG blob (`toBlob`). |
| **R10** | Profile `Poems` tab & Collection poem links | `/u/:username` **Poems** tab replaces its placeholder with `ProfilePoemsTab` (`GET /users/{username}/poems`, language filter pills, cursor `"Load more"`, 4 UI states, clickable poem titles -> `/p/:poemId`, Share Card trigger, and owner `"Write a poem"` CTA on empty state). `CollectionPoemCard` in `CollectionPage` links poem titles to `/p/:poemId` and adds a Share Card button. |

### Non-Goals (Do Not Implement)
- Social interactions (Like, Repost, Follow, Comments, Block, Report) — deferred to `M1-5a` / `M1-5b`.
- Feeds, Explore, Trending, Writers, Search, or clickable hashtag search routes — deferred to `M1-6a` / `M1-6b`.
- Async Gemini AI Analysis panel or AI Draft drawer — deferred to `M1-7b` / `M1-7c`.
- Anything in `docs/DEFERRED.md` (PDF chapbook export, audio recitations, UI chrome i18n, Persian).

---

## 2. Ordered Implementation Plan

### Step 1 — Backend Stateless Prosody Preview & Client Codegen
1. `apps/api/internal/poems/service.go`: Add `PreviewProsodyInput` and `(s *Service) PreviewProsody(in PreviewProsodyInput) (prosody.Result, *platform.ErrorResponse)` validating `content <= 15000` runes and `language` in `"" | en | ur | tr | bn | ar`, normalizing line endings via `NormalizePoemContent`, and returning `prosody.Analyze(lang, content)`.
2. `apps/api/internal/poems/handler.go`: Register `POST /api/v1/poems/preview-prosody` (`OperationID: "poems-preview-prosody"`, `Middlewares: authWithReadLimit`, status `200`).
3. `apps/api/internal/poems/service_test.go`: Add unit + HTTP tests covering all 5 languages (`en`, `ur`, `tr`, `bn`, `ar`), empty language auto-detect, `401` unauthenticated, `422` invalid language & `> 15000` chars.
4. `specs/api-contract.md`: Document `POST /poems/preview-prosody` in §5.
5. Run `make gen` to regenerate `apps/api/openapi.yaml` and `packages/api-client/src/schema.d.ts`; export `ProsodyResult`, `ProsodyMeter`, and `DetectLanguage` aliases from `packages/api-client/src/index.ts`.

### Step 2 — Self-Hosted Fonts & Shared Poetry/Canvas Primitives
1. `apps/web/package.json`: Install `@fontsource/playfair-display`, `@fontsource/manrope`, `@fontsource/newsreader`, `@fontsource/noto-nastaliq-urdu`, `@fontsource/amiri`, `@fontsource/noto-serif-bengali` (`pnpm --filter web add ...`).
2. `apps/web/src/main.tsx`: Import required static weight CSS files (`400`/`600`/`700` per family as available in each package).
3. `apps/web/src/shared/poetry.ts`: Extract shared script helpers (`poemDirection`, `poemFontClass`, `poemCanvasFontFamily`, `poemLineHeightRatio`, `splitPoemStanzas`, `getExcerptLines`, `formatPoemDate`) and reuse them in `CollectionPage.tsx`, `ProfilePoemsTab.tsx`, `PoemReaderPage.tsx`, and `WritePoemPage.tsx`.
4. `apps/web/src/shared/poemCardCanvas.ts`: Implement pure HTML5 Canvas 2D share-card renderer supporting `1080x1350` (4:5) & `1200x630` (landscape), `parchment` & `charcoal` palettes, `waitForPoemFonts(language)`, RTL/LTR line wrapping & stanza rendering, author `@username`, and `qafia` URL footer, plus PNG `exportPoemCardPng(canvas)` helper.

### Step 3 — Shared Prosody Panel, Share Card Modal & Poem Reader (`/p/:poemId`)
1. `apps/web/src/features/poem/ProsodyPanel.tsx`: Compact, accessible prosody breakdown component handling `en` (`syllable_rhyme`), `ur` (`radif_qafia`: `radif`, `qafiaStems`, `isMatla` pill, `formHint`), `tr` (`hece`: pattern, `caesura`, `redif`, `uyakStems`), `bn` (`matra`), and `ar` (`pending_m2` note), plus per-line syllable breakdown toggle.
2. `apps/web/src/features/poem/ShareCardModal.tsx`: Accessible dialog with aspect ratio toggle (`1080x1350` / `1200x630`), theme toggle (`Parchment` / `Charcoal Ink`), start/end line range controls (capped at 12 lines), live canvas preview, error fallback, and Download PNG action.
3. `apps/web/src/features/poem/PoemReaderPage.tsx`: Public/`OptionalAuth` `/p/:poemId` route with all 4 UI states, per-script stanza rendering (`1.25rem` stanza spacing, `max-w-[65ch]`), `ProsodyPanel`, Share Card modal trigger (published poems), and owner lifecycle controls (`Edit`, `Publish`, `Unpublish`, `Archive`, `Delete` confirmation modal) with TanStack Query cache invalidation.

### Step 4 — RTL Editor (`/write`, `/write/:poemId`) & Drafts Drawer
1. `apps/web/src/features/editor/draftStorage.ts`: Safe `sessionStorage` backup/read/clear helper keyed by `qafia:draft:<id>` (guards quota/unavailable storage errors).
2. `apps/web/src/features/editor/DraftsDrawer.tsx`: Collapsible `"My Drafts & Poems"` panel using `useInfiniteQuery` on `GET /api/v1/poems/mine?status=draft|published|archived` with status filter tabs, 4 states, and links to `/write/:poemId` & `/p/:poemId`.
3. `apps/web/src/features/editor/WritePoemPage.tsx`: Distraction-free editor for `/write` (new) and `/write/:poemId` (edit) featuring:
   - Primary language selector, manual RTL/LTR toggle, secondary language chips (max 2), hashtag chip input (max 5).
   - Debounced (`500ms`) script-detection suggestion chip (`POST /poems/detect-language`) when detected language differs from selected language (`confidence >= 0.5`).
   - Debounced (`600ms`) live prosody preview (`POST /poems/preview-prosody`) rendered in `ProsodyPanel`.
   - `sessionStorage` restore/discard banner + `beforeunload` dirty guard.
   - Save Draft / Save Changes / Publish buttons, unverified-email guard, `422` field error mapping, and `meta.addedLanguage` notice + `refreshUser()`.

### Step 5 — Shell, Profile Poems Tab, Collection Links & Docs
1. `apps/web/src/app/shell.tsx` & `apps/web/src/App.tsx`: Activate `Write` nav links (desktop & mobile) and register `/write`, `/write/:poemId`, and `/p/:poemId`.
2. `apps/web/src/features/profile/ProfilePoemsTab.tsx` & `apps/web/src/features/profile/ProfilePage.tsx`: Replace Profile `Poems` placeholder with paginated published poems list (`GET /users/{username}/poems`), language filter pills, `/p/:poemId` links, and Share Card button.
3. `apps/web/src/features/collections/CollectionPage.tsx`: Reuse `shared/poetry.ts` helpers, link `CollectionPoemCard` titles to `/p/:poemId`, and add Share Card button.
4. `specs/codebase-map.md`: Add `src/shared/` to the Web SPA key entry files row.

### Step 6 — Automated Tests
1. `apps/web/src/features/editor/editor.test.tsx`: Test `/write` & `/write/:poemId` flows—RTL auto-direction & manual toggle, script-detection suggestion chip apply, live prosody preview render, `sessionStorage` backup & restore/discard banner, `beforeunload` dirty warning, unverified-email publish guard, `meta.addedLanguage` notice, `422` field errors, and Drafts drawer filtering.
2. `apps/web/src/features/poem/poem.test.tsx`: Test `/p/:poemId` 4 UI states, Urdu/Turkish/English/Bengali/Arabic `ProsodyPanel` rendering, owner lifecycle mutations (`Publish`, `Unpublish`, `Archive`, `Delete`), `ShareCardModal` aspect/theme/excerpt-cap controls & canvas export call (mocked 2D context + `toBlob`), and `ProfilePoemsTab` rendering/filtering.
3. Update `apps/web/src/features/profile/profile-settings.test.tsx` / `apps/web/src/App.test.tsx` only where `Write` nav or Profile `Poems` tab assertions changed.

---

## 3. Verification Checklist

### Targeted Iteration Checks
- Go API: `go test -race ./internal/poems/...`
- Codegen sync: `make gen` (verify clean OpenAPI + `@qafia/api-client` types)
- Web unit/component tests: `pnpm --filter web test`
- Web lint & types: `pnpm --filter web biome check` and `pnpm --filter web typecheck`

### Final Verification Gate
- Run full `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit --audit-level=high`).

### Runtime / MCP Smoke Check (Warranted — UI + Full-Stack Route Slice)
- Boot stack via `make up` and verify live flows in `chrome-devtools-mcp`:
  1. Sign in as a verified user, navigate to `/write` via the left nav, paste an Urdu ghazal, verify script-detection chip switches to `ur` + `dir="rtl"` + `Noto Nastaliq Urdu` font loaded (zero network font errors), and confirm live prosody preview shows `radif` / `qafia`.
  2. Reload page with unsaved edits and confirm `sessionStorage` restore banner appears; restore and publish poem -> redirected to `/p/:poemId`.
  3. On `/p/:poemId`, inspect rendered RTL verse, Prosody panel, and open **Share Card** modal: toggle `1080x1350` / `1200x630` and `Parchment` / `Charcoal Ink`, verify live canvas renders with zero console/CORS errors, and verify PNG download triggers.
  4. Visit `/u/:username` Poems tab and verify the published poem appears and links to `/p/:poemId`; test Archive -> Re-publish lifecycle and confirm Drafts drawer lists drafts/archived poems.
  5. Verify zero console errors and zero failed API/font requests, then `docker compose down`.

### Minimal Manual Checks
- Visual typography spot-check on exported PNGs for Urdu (`Noto Nastaliq Urdu` line-height `2.35`, no clipped ascenders/descenders) and Bengali/Arabic/English/Turkish alignment in both `Parchment` and `Charcoal Ink` themes.
