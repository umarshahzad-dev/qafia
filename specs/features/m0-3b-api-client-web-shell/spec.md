# M0-3b — OpenAPI Codegen, `@qafia/api-client` & Minimal Web Shell

- **Branch:** `feat/m0-3b-api-client-web-shell`
- **Decisions Locked:** `1A` (approved `openapi-fetch`, `react-router`, `@tanstack/react-query`, and `Makefile` `gen` update in one slice), `2A` (active links only: `/`, `/terms`, `/privacy`), `3A` (defer `@fontsource` installs to M1 Poetry Editor; CSS font stacks + `lang`/`dir` now).

## 1. Requirements & Non-Goals

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | `make gen` OpenAPI-to-TS codegen pipeline | `make gen` runs `cd apps/api && sqlc generate`, `cd apps/api && go run ./cmd/api --export-openapi openapi.yaml`, and `pnpm --filter @qafia/api-client generate`, exiting `0`. Generated `apps/api/openapi.yaml` and `packages/api-client/src/schema.d.ts` use LF line endings, are committed to Git, and include `GET /api/v1/languages` (`LanguageDTO`, `ErrorResponse`). |
| **R2** | Typed `@qafia/api-client` wrapper | `packages/api-client/src/index.ts` exports `normalizeApiBaseUrl(rawUrl)`, `createApiClient(baseUrl)` (typed `openapi-fetch` client bound to generated `paths`), `extractApiErrorMessage(err, fallback)`, and exported types (`paths`, `components`, `Language`, `ApiErrorEnvelope`). `normalizeApiBaseUrl("http://localhost:8080/api/v1")` returns `"http://localhost:8080"` (stripping trailing `/` and `/api/v1`) so `client.GET("/api/v1/languages")` requests `http://localhost:8080/api/v1/languages` without double `/api/v1`. |
| **R3** | Ink & Parchment theme tokens & switcher | `apps/web/src/index.css` defines all 8 tokens from `specs/ui-ux.md` §1 (`--bg-canvas`, `--bg-surface`, `--bg-subtle`, `--text-primary`, `--text-muted`, `--border-hairline`, `--accent-primary`, `--accent-danger`) for Light (`#FAF7F0` canvas, `#8C2D38` accent) and Dark (`#121110` canvas, `#D49A5A` accent) modes via `[data-theme="dark"]` and `@media (prefers-color-scheme: dark)` fallback, plus CSS script font stacks/line-heights (`ur: 2.35`, `ar: 2.0`, `bn: 1.9`, `en/tr: 1.75`), `2px` visible `:focus-visible` outlines, and `prefers-reduced-motion` rules. `ThemeProvider` defaults to `system`, switches between `light` / `dark` / `system`, persists preference in `localStorage` key `qafia:theme`, and sets `<html data-theme="light|dark">`. |
| **R4** | Responsive minimal editorial shell | Desktop (`>=1024px`) renders a 3-column layout: `220px` sticky left rail (Qafia wordmark + active `Home` nav link), `max-w-[680px]` center `<main>`, and `300px` right context rail (theme switcher + `/terms` & `/privacy` links). Mobile (`<1024px`) renders a sticky `<header>` (wordmark + compact theme toggle) and fixed bottom `<nav>` (`Home`, `Terms`, `Privacy`) with `>=44x44px` touch targets. Uses semantic landmarks (`<header>`, `<nav>`, `<main>`, `<aside>`). |
| **R5** | Live `/api/v1/languages` view with 4 UI states | Home route (`/`) fetches `GET /api/v1/languages` via TanStack Query + `@qafia/api-client` (`VITE_API_BASE_URL` defaulting to `http://localhost:8080/api/v1`) and renders 4 explicit states: (1) **Loading**: structural skeleton rows matching card dimensions (`aria-busy="true"`), (2) **Populated**: language cards showing English name, native name with explicit `lang="<code>"` and `dir="ltr"\|"rtl"`, ISO badge, and script direction badge, (3) **Empty**: concise 1-line message (`"No active languages configured yet."`) + Refresh button, (4) **Error**: human-readable message from `extractApiErrorMessage` (never raw JSON or stack traces) + Retry button triggering `refetch()`. |
| **R6** | React Router v7 routes & legal pages | Router serves `/` (Home), `/terms` (Terms of Service covering poet copyright retention, 13+ eligibility, content moderation, and Gemini AI processing disclosure), `/privacy` (Privacy Policy covering collected data, `HttpOnly` auth cookies, Gemini data disclosure, and account deletion rights), and `*` (404 page with link back to `/`). |
| **R7** | Quality, security & CI gates | `make check` (`golangci-lint`, `govulncheck`, `go test`, `biome check`, `typecheck`, `vitest`, `pnpm audit --audit-level=high`) exits `0` with zero skipped tests, zero Biome warnings, zero TS strict errors, and zero auth tokens in `localStorage`/`sessionStorage`. |

### Non-Goals
- No auth pages (`/login`, `/register`, etc.), poem feeds, editor, profiles, or search (M1).
- No disabled/stub M1 nav links in the shell (`2A`).
- No `@fontsource` webfont package installs (`3A`, deferred to M1 Poetry Editor).
- No Go API route or SQL schema changes.
- No Playwright E2E suite (M2) and nothing from `docs/DEFERRED.md`.

## 2. Ordered Implementation Plan

| Step | File(s) | Action |
| --- | --- | --- |
| 1 | `packages/api-client/package.json`, `apps/web/package.json` | Add `openapi-fetch` to `packages/api-client` (`dependencies`), and `react-router` (v7) + `@tanstack/react-query` to `apps/web` (`dependencies`). Run `pnpm install` (outside sandbox on Windows per `AGENTS.md`/lessons) to update `pnpm-lock.yaml`. |
| 2 | `Makefile` | Update `gen` target to run: `cd apps/api && sqlc generate`, `cd apps/api && go run ./cmd/api --export-openapi openapi.yaml`, `pnpm --filter @qafia/api-client generate`. |
| 3 | `apps/api/openapi.yaml`, `packages/api-client/src/schema.d.ts`, `packages/api-client/src/index.ts` | Run `make gen` (or equivalent commands) to generate `openapi.yaml` and `schema.d.ts` (verify LF endings). Implement `normalizeApiBaseUrl`, `createApiClient`, `extractApiErrorMessage`, and type exports (`paths`, `components`, `Language`, `ApiErrorEnvelope`) in `packages/api-client/src/index.ts`. |
| 4 | `apps/web/src/index.css` | Define Ink & Parchment CSS custom properties (`light` and `dark` via `[data-theme]` + `prefers-color-scheme`), Tailwind v4 `@theme` color mappings, per-script typography utility classes (`.lang-ur`, `.lang-ar`, `.lang-bn`, `.lang-ltr`), `2px` `:focus-visible` focus rings, and `prefers-reduced-motion` media query. |
| 5 | `apps/web/src/app/providers.tsx` | Implement `ThemeProvider` + `useTheme` (`light` \| `dark` \| `system`, persisted in `qafia:theme`, syncing `<html data-theme>`), `QueryClientProvider` (configurable `QueryClient` prop for tests), and `ApiClientProvider` + `useApiClient` (defaulting to `createApiClient(import.meta.env.VITE_API_BASE_URL ?? "http://localhost:8080/api/v1")`). |
| 6 | `apps/web/src/app/shell.tsx` | Build responsive Ink & Parchment layout shell (`AppShell`) wrapping `<Outlet />`: desktop 3-column grid (`220px` left rail / `max-w-[680px]` `<main>` / `300px` right rail with theme selector & legal links) and mobile sticky `<header>` + fixed bottom `<nav>` (`min-h-11 min-w-11` touch targets). |
| 7 | `apps/web/src/features/home/HomePage.tsx` | Build `HomePage` querying `GET /api/v1/languages` via TanStack Query (`queryKey: ["languages"]`) and rendering explicit Loading skeleton, Populated cards (with `lang` & `dir` attributes on native script names), Empty state + Refresh, and Error state (`extractApiErrorMessage`) + Retry. |
| 8 | `apps/web/src/features/legal/LegalPages.tsx` | Implement `TermsPage` (`/terms`), `PrivacyPage` (`/privacy`), and `NotFoundPage` (`*`) using editorial typography and surface tokens. |
| 9 | `apps/web/src/App.tsx`, `apps/web/src/main.tsx` | Wire React Router v7 routes (`AppRoutes` usable with both `BrowserRouter` in `App` and `MemoryRouter` in tests) inside `AppProviders` + `AppShell`. |
| 10 | `apps/web/src/App.test.tsx` | Add Vitest + Testing Library tests covering `normalizeApiBaseUrl`, `extractApiErrorMessage`, `ThemeProvider` (`system`/`light`/`dark` -> `<html data-theme>` + persistence), all 4 states of `HomePage` (including Retry recovery and `lang`/`dir` attributes), and `/terms`, `/privacy`, and 404 routes. |
| 11 | `specs/codebase-map.md`, `specs/roadmap.md` | Update `specs/codebase-map.md` key entry files for `apps/api/` (`openapi.yaml`), `packages/api-client/` (`src/schema.d.ts`, `src/index.ts`), and `apps/web/` (`src/app/`, `src/features/`); mark `M0-3b` `[x]` in `specs/roadmap.md` once all checks pass. |

## 3. Verification Checklist

### Automated Checks
- [ ] `make gen` exits `0` and leaves a clean, reproducible LF-formatted `apps/api/openapi.yaml` and `packages/api-client/src/schema.d.ts`.
- [ ] Unit tests (`pnpm --filter web test`):
  - `normalizeApiBaseUrl` strips trailing `/api/v1`, `/api/v1/`, and `/` while preserving origin/host.
  - `extractApiErrorMessage` reads `error.message` from Qafia error envelopes and falls back cleanly on unknown/network errors.
  - `HomePage` **Loading** state renders structural skeleton (`aria-busy="true"`).
  - `HomePage` **Populated** state renders `en`, `ur`, `tr`, `bn`, `ar` with `lang="ur"` + `dir="rtl"` on Urdu (`اردو`) and `lang="ar"` + `dir="rtl"` on Arabic (`العربية`).
  - `HomePage` **Empty** state renders empty message and Refresh button.
  - `HomePage` **Error** state renders safe error message (no raw JSON) and clicking **Retry** refetches into Populated state.
  - Theme selector toggles `light` -> `dark` -> `system`, updates `document.documentElement.dataset.theme`, and persists `qafia:theme`.
  - Routes `/terms`, `/privacy`, and `/unknown-route` render expected headings, legal disclosures (copyright + Gemini AI), and link back to `/`.
- [ ] Static & security checks (`make check` or exact constituent commands on Windows if `-race` lacks gcc, reporting exact output):
  - `cd apps/api && golangci-lint run`
  - `cd apps/api && govulncheck ./...`
  - `cd apps/api && go test ./...` (and `-race` where CGO/gcc is available)
  - `pnpm --filter web biome check`
  - `pnpm --filter web typecheck`
  - `pnpm --filter web build` (verify Vite production bundle resolves `@qafia/api-client`)
  - `pnpm --filter web test`
  - `pnpm audit --audit-level=high`

### Minimal Manual / Live Stack Check (Reconnaissance-First)
- [ ] Start local stack (`make up` or API + `pnpm --filter web dev`), wait for `GET /readyz` `200 OK` and Vite idle.
- [ ] Verify rendered DOM in browser at `http://localhost:5173`: inspect live `/api/v1/languages` cards (`en`, `ur`, `tr`, `bn`, `ar` with RTL rendering), toggle `Light`/`Dark`/`System` theme, navigate to `/terms` and `/privacy`, and verify desktop (`>=1024px`) 3-column and mobile (`375px`) sticky-top + bottom-nav layouts with zero console errors.
