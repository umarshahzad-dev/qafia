# M1-1c — Design-Token Guardrails, Web Auth Provider & Auth Screens

- **Branch:** `feat/m1-1c-web-auth`
- **Roadmap Slice:** `M1-1c — Web Auth Provider & Auth Screens` (+ prerequisite design-token & brand guardrails)
- **Authoritative Refs:** `specs/ui-ux.md`, `specs/api-contract.md`, `specs/architecture.md`, `specs/vision.md`, `specs/lessons.md`, `AGENTS.md`

---

## 1. Requirements & Non-Goals

### Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| **R1** | **Design Tokens & Brand Identity Guardrail** | `specs/ui-ux.md` defines `--accent-success` (Light `#1E6B4B` / Dark `#52B788`) and `--accent-warning` (Light `#9A5B13` / Dark `#E5A93B`) — all `>= 4.5:1` contrast on `--bg-surface` and `--bg-subtle` — plus a concise **Brand Identity** block. `apps/web/src/index.css` declares both custom properties in Light, Dark, and `@media (prefers-color-scheme: dark)` blocks and exposes `--color-success: var(--accent-success)` and `--color-warning: var(--accent-warning)` inside `@theme inline`. `AGENTS.md` explicitly mandates semantic theme tokens from `apps/web/src/index.css` for all UI components (banning raw hex colors and default Tailwind palette classes like `bg-gray-900` or `text-amber-500`). |
| **R2** | **In-Memory `AuthProvider` & Authenticated API Client** | On mount, `AuthProvider` runs a single-flight `POST /api/v1/auth/refresh` with `credentials: "include"` and `X-Requested-With: QafiaWeb` (concurrent calls / React 19 StrictMode double-mount share one promise and issue exactly 1 HTTP request). `accessToken` is kept in JS memory only (`localStorage` and `sessionStorage` contain zero JWT/refresh keys). API middleware attaches `Authorization: Bearer <token>` when present and, on `401 UNAUTHENTICATED` for non-public-auth paths, runs one single-flight refresh and retries the original request once before clearing session. `logout()` calls `POST /api/v1/auth/logout` (`credentials: "include"`, `X-Requested-With: QafiaWeb`), clears memory token/user, and clears TanStack Query cache. Session hydration syncs `ThemeProvider` when `user.theme` is `light \| dark \| system`. |
| **R3** | **Unverified-Email Sticky Banner & Shell Auth Controls** | `AppShell` displays a sticky warning banner (`border-warning/30 bg-surface text-ink`, `text-warning` indicator, non-color-only icon/label) whenever `status === "authenticated"` and `!user.emailVerified`. Banner includes `"Resend verification email"` (`POST /api/v1/auth/resend-verification`) with explicit `idle`, `sending` (disabled), `sent` (`role="status"`, `text-success`), `alreadyVerified` (refreshes `user` via `GET /api/v1/auth/me` so banner dismisses), and `error` (`role="alert"`, `text-danger`) states. Desktop left rail and mobile bar/header render `Sign in` (`/login`) + `Join` (`/register`) for guests, compact loading placeholder while `status === "loading"`, and `@username` + `Sign out` for authenticated users (`>= 44x44px` mobile touch targets). |
| **R4** | **Login & Register Screens (`/login`, `/register`)** | `/login` validates email + password, calls `POST /api/v1/auth/login`, renders safe `error.message` on failure (`401 INVALID_CREDENTIALS`, `403 ACCOUNT_SUSPENDED`, `429 RATE_LIMITED`), stores session on `200`, and redirects to safe relative `?next=` (starts with `/`, not `//`) or `/`. `/register` loads `GET /api/v1/languages` (explicit loading, populated, and error+retry states), enforces `username` (`^[a-z0-9_]{3,30}$`), `displayName` (`1–60`), `password` (`8–128`), `selectedLanguages` (`1–5`, invariant `primaryLanguage ∈ selectedLanguages`), `ageConfirmed`, and `termsAccepted` (linking `/terms`, `/privacy`), maps backend `error.fields` inline per field, stores session on `201`, and redirects to `/`. Authenticated users navigating to `/login` or `/register` redirect to `/`. |
| **R5** | **Google Sign-In & 1-Step Onboarding** | Shared Google auth section on `/login` and `/register` stays hidden when `VITE_GOOGLE_CLIENT_ID` is empty (unless test override prop is injected). When configured, lazily loads `https://accounts.google.com/gsi/client`, renders the GIS button synced with `resolvedTheme`, and posts `{ idToken }` to `POST /api/v1/auth/google`. `200` stores session and redirects to `/`. `422 ONBOARDING_REQUIRED` reveals an inline 1-step onboarding form (retaining `idToken` in React state only) collecting `username`, optional `displayName`, `primaryLanguage`, `selectedLanguages`, `ageConfirmed`, and `termsAccepted`, then resubmits `POST /api/v1/auth/google`. `409 EMAIL_EXISTS_UNVERIFIED` displays clear guidance to sign in with password and verify email first. |
| **R6** | **Verification & Password Recovery (`/verify-email`, `/forgot-password`, `/reset-password`)** | `/verify-email?token=...` auto-submits `POST /api/v1/auth/verify-email` once per token (StrictMode-safe deduplication), rendering loading, verified (`role="status"`, `text-success`, calls `refreshUser()` if signed in so banner clears), or missing/invalid-token error (`role="alert"`, `text-danger`, with Resend CTA if signed in or Sign in link if guest). `/forgot-password` submits `POST /api/v1/auth/forgot-password` and always shows a generic anti-enumeration confirmation (`role="status"`, `text-success`). `/reset-password?token=...` shows an error + `/forgot-password` link when token is missing, validates `newPassword` (`8–128`) + confirmation match, submits `POST /api/v1/auth/reset-password`, and renders success (`text-success` + `/login` link) or error (`/forgot-password` link). |
| **R7** | **Semantic Token Compliance & Accessibility** | Zero raw hex color literals or default Tailwind palette classes (e.g., `bg-gray-*`, `text-amber-*`, `border-red-*`) in `apps/web/src/**/*.tsx`. All form controls have programmatic `<label>` associations, `aria-invalid`, and `aria-describedby` for inline errors; status feedback uses `role="status"` and errors use `role="alert"`; keyboard focus rings remain visible (`:focus-visible`). |

### Non-Goals
- No backend Go code, SQL migrations, `openapi.yaml`, or `docker-compose.yml` modifications (`M1-1a`/`M1-1b` already provide every required endpoint and `VITE_GOOGLE_CLIENT_ID` env passthrough).
- No `/settings` screens (`change-password`, `DELETE /users/me`, `Appearance` API save) or `/u/:username` profile screen (`M1-2b`).
- No dead nav links to unimplemented routes (`/explore`, `/write`, `/notifications`, `/settings`).

---

## 2. Ordered Implementation Plan

Execute strictly in order so the design-token guardrails exist before any auth UI is written.

### Phase A — Design-Token & Brand Guardrails (Prerequisite)
1. **`specs/ui-ux.md`**
   - In Section 1 (`Visual Direction & Design Tokens`), add two rows to the token table:
     - `--accent-success`: Light `#1E6B4B` / Dark `#52B788` — Verified states, confirmations, positive feedback.
     - `--accent-warning`: Light `#9A5B13` / Dark `#E5A93B` — Unverified-email banner, stale AI badge, non-destructive cautions.
   - Add a concise **Brand Identity** subsection under Section 1: wordmark `Qafia` set in `Playfair Display` (`font-display`), tagline *"Multilingual poetry sanctuary"*, tactile Ink & Parchment discipline (hairline rules, quiet parchment/charcoal surfaces, restrained burgundy/amber accents, zero neon/purple gradients), and strict semantic-token-only styling.
2. **`apps/web/src/index.css`**
   - Mirror `--accent-success` and `--accent-warning` in `:root, :root[data-theme="light"]`, `:root[data-theme="dark"]`, and `@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) }`.
   - Expose `--color-success: var(--accent-success);` and `--color-warning: var(--accent-warning);` in `@theme inline`.
3. **`AGENTS.md`**
   - Add an explicit guardrail under `Always` / `Never`: all UI components in `apps/web` must strictly use semantic theme tokens from `apps/web/src/index.css` (`@theme inline`) — never raw hex values or default Tailwind palette classes (e.g., `bg-gray-900`, `text-amber-500`).

### Phase B — Typed Client Helpers & Auth Provider
4. **`packages/api-client/src/index.ts`**
   - Export `PrivateUser = components["schemas"]["PrivateUserDTO"]`, `Session = components["schemas"]["SessionDTO"]`, and `ApiErrorDetail = components["schemas"]["ErrorDetail"]`.
   - Add `extractApiErrorDetail(err: unknown, fallback?: string): { code?: string; message: string; fields?: Record<string, string[]> }` reusing safe envelope parsing (never exposing raw JSON/stack traces).
5. **`apps/web/src/vite-env.d.ts`**
   - Add `readonly VITE_GOOGLE_CLIENT_ID?: string;` to `ImportMetaEnv`.
6. **`apps/web/src/app/auth.tsx`** (new)
   - Implement `AuthProvider` and `useAuth()`:
     - Constants: `CSRF_HEADER_NAME = "X-Requested-With"`, `CSRF_HEADER_VALUE = "QafiaWeb"`.
     - State: `status` (`"loading" | "authenticated" | "unauthenticated"`), `user: PrivateUser | null`, `accessToken` in memory ref + state.
     - Single-flight `refreshSession()` helper (`inFlightRefreshRef` / module-scoped dedupe per client instance so StrictMode double-mount issues only 1 `POST /api/v1/auth/refresh` with `credentials: "include"` + `X-Requested-With: QafiaWeb`).
     - Register `openapi-fetch` middleware (`onRequest` injects `Authorization: Bearer <token>` when present and sets `credentials: "include"`; `onResponse` detects `401` with `error.code === "UNAUTHENTICATED"` on non-public-auth endpoints, runs single-flight refresh once, and retries once with a `x-qafia-retried` guard header/WeakSet to prevent infinite loops).
     - `setSession(session: Session)` updates in-memory token + user and syncs `ThemeProvider` (`light | dark | system`).
     - `refreshUser()` calls `GET /api/v1/auth/me` and updates `user`.
     - `logout()` calls `POST /api/v1/auth/logout` (`credentials: "include"`, `X-Requested-With: QafiaWeb`), clears memory token/user, and calls `queryClient.clear()`.
     - Support optional `initialSession?: Session | null` and `skipInitialRefresh?: boolean` props for isolated tests.
7. **`apps/web/src/app/providers.tsx`**
   - Configure default `createApiClient` with `credentials: "include"`.
   - Wrap children in `AuthProvider` inside `ThemeProvider` + `QueryClientProvider` + `ApiClientContext.Provider`, forwarding optional test props (`initialSession`, `skipInitialRefresh`).

### Phase C — Shell Banner & Auth Screens
8. **`apps/web/src/app/shell.tsx`**
   - Add sticky `UnverifiedEmailBanner` when `status === "authenticated" && user && !user.emailVerified`, styled strictly with semantic tokens (`border-warning/30 bg-surface`, `text-warning`, `text-success`, `text-danger`) and one-click `Resend verification email` action.
   - Add auth controls in desktop left rail and mobile header/nav:
     - Guest: `Sign in` (`/login`), `Join` (`/register`).
     - Authenticated: display name, `@username`, unverified indicator pill if `!user.emailVerified`, and `Sign out` button.
     - Loading: subtle skeleton pill (`bg-subtle`) to avoid layout shift.
9. **`apps/web/src/features/auth/GoogleAuthSection.tsx`** (new)
   - Reads `VITE_GOOGLE_CLIENT_ID` (or optional test `clientId` / `onMockCredential` prop). Returns `null` when unset.
   - Lazily loads `https://accounts.google.com/gsi/client` once (singleton script promise), initializes `google.accounts.id`, and renders the button with theme matching `resolvedTheme`.
   - Submits `{ idToken }` to `POST /api/v1/auth/google`:
     - `200` -> `setSession` + redirect.
     - `422 ONBOARDING_REQUIRED` -> renders inline 1-step onboarding form (retaining `idToken` in React state only) reusing the live language picker and consent checkboxes.
     - `409 EMAIL_EXISTS_UNVERIFIED` -> renders `role="alert"` banner with clear password-login + verification instructions.
10. **`apps/web/src/features/auth/AuthEntryPages.tsx`** (new)
    - Shared semantic-token form primitives (`AuthCard`, `FieldError`, `FormAlert`, `LanguagePreferencesFields` consuming `GET /api/v1/languages` with loading/error+retry states and enforcing `primaryLanguage ∈ selectedLanguages`).
    - `LoginPage` (`/login`) and `RegisterPage` (`/register`), safe `?next=` helper, redirect to `/` when already authenticated, inline `error.fields` mapping, and `GoogleAuthSection` integration.
11. **`apps/web/src/features/auth/AuthRecoveryPages.tsx`** (new)
    - `VerifyEmailPage` (`/verify-email`) with StrictMode-safe one-shot token submission, loading / verified (`text-success`, syncs `refreshUser()` if signed in) / missing-or-invalid token states (with Resend CTA when signed in).
    - `ForgotPasswordPage` (`/forgot-password`) with generic confirmation (`text-success`).
    - `ResetPasswordPage` (`/reset-password`) reading `?token=`, missing-token state, `newPassword` + confirm validation, and success/error states.
12. **`apps/web/src/App.tsx`**
    - Mount `/login`, `/register`, `/forgot-password`, `/reset-password`, `/verify-email` inside `AppShell`.

### Phase D — Tests & Spec Sync
13. **`apps/web/src/App.test.tsx`** & **`apps/web/src/features/auth/auth.test.tsx`** (new)
    - Keep all existing `App.test.tsx` assertions intact (pass `skipInitialRefresh` or make fetch mocks URL-aware so existing home/legal tests remain deterministic).
    - Add comprehensive `auth.test.tsx` covering every requirement `R2`–`R7`.
14. **Docs Update on Completion**
    - Mark `M1-1c` `[x]` in `specs/roadmap.md`.
    - Update `specs/codebase-map.md` only if needed (top-level `src/app/` and `src/features/` entries already exist).

---

## 3. Verification Checklist

### Automated Unit & Integration Tests (`apps/web`)
- [ ] **Token & Guardrail Static Check:** Verify `specs/ui-ux.md`, `apps/web/src/index.css`, and `AGENTS.md` contain `--accent-success` (`#1E6B4B` / `#52B788`), `--accent-warning` (`#9A5B13` / `#E5A93B`), `@theme inline` tokens, Brand Identity block, and token rule; assert zero raw hex literals or default Tailwind color palette classes across `apps/web/src/**/*.tsx`.
- [ ] **`AuthProvider` & Refresh Deduplication:** Mount under `<React.StrictMode>` -> assert exactly 1 `POST /api/v1/auth/refresh` request with `X-Requested-With: QafiaWeb`; assert `localStorage` and `sessionStorage` have zero JWT/refresh entries; verify `401 UNAUTHENTICATED` triggers 1 refresh + 1 retry; verify `logout()` sends `X-Requested-With: QafiaWeb`, clears user/token, and clears TanStack Query cache.
- [ ] **Unverified Banner & Shell:** Authenticated unverified user sees sticky banner -> clicking `Resend verification email` handles `sent`, `alreadyVerified` (dismisses banner after `/auth/me`), and `error` states; verified user does not see banner; guest sees `Sign in` / `Join`.
- [ ] **Login & Register:** `/login` handles `200` (redirects to safe `?next=` or `/`, rejects unsafe `?next=//evil.com`), `401` safe error, and redirects when already authenticated. `/register` enforces client validation, `primaryLanguage ∈ selectedLanguages`, renders inline server `fields` errors (`422`/`409`), signs in on `201`, and redirects to `/`.
- [ ] **Google Auth & Onboarding:** Hidden when `VITE_GOOGLE_CLIENT_ID` is unset; with injected client/callback, `200` signs in, `422 ONBOARDING_REQUIRED` renders 1-step onboarding form and resubmits with `idToken` + onboarding fields, `409 EMAIL_EXISTS_UNVERIFIED` displays clear guidance.
- [ ] **Recovery & Verification:** `/verify-email?token=abc` fires `POST /api/v1/auth/verify-email` once under StrictMode, updates signed-in user state on `200`, handles missing/expired token; `/forgot-password` shows generic `200` confirmation; `/reset-password?token=xyz` handles missing token, mismatch validation, and `200`/error states.

### Combined Quality Gate
- [ ] Run `make check` (`golangci-lint`, `govulncheck`, `go test -race`, `biome check`, `typecheck`, `vitest`, `pnpm audit`) and confirm 100% pass with real command output.

### Reconnaissance-First Browser E2E / Live Smoke Verification (`make up`)
1. Start local stack (`make up`) and wait until `http://localhost:8080/readyz` returns `200` and `http://localhost:5173` serves the SPA.
2. Inspect rendered DOM selectors at `/register`, `/login`, `/forgot-password`, `/verify-email`, `/reset-password` in both Light and Dark themes before asserting visual layout, contrast, and focus rings.
3. End-to-end live check:
   - Register a new user at `/register` -> verify redirect to `/` + sticky unverified-email banner + zero tokens in `localStorage`/`sessionStorage`.
   - Reload page (`F5`) -> confirm silent `/api/v1/auth/refresh` keeps user signed in.
   - Open Mailpit (`http://localhost:8025`), click the `/verify-email?token=...` link -> confirm verified state and sticky banner disappears.
   - Sign out -> confirm cookie cleared and guest links return; test `/forgot-password` -> open Mailpit `/reset-password?token=...` link -> reset password -> log in with new password.
