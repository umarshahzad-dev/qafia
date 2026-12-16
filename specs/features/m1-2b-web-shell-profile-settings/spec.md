# M1-2b — Web App Shell, Profile & Settings UI

> Branch: `feat/m1-2b-web-shell-profile-settings` | Stack: React 19, Vite, TypeScript (`strict: true`), Tailwind CSS v4 (semantic tokens only), React Router v7, TanStack Query, `@qafia/api-client`.
> Decisions locked: **1A** (full 3-col/mobile shell with visually disabled upcoming nav slots), **2A** (password default + optional Google step-up toggle for account deletion; zero API changes), **3A** (single cohesive M1-2b slice).

## 1. Requirements & Non-Goals

### Requirements

| ID | Requirement & Measurable Pass/Fail Criteria |
| --- | --- |
| **R1** | **Responsive 3-Column Desktop & Mobile Nav Shell:** At `>= 1024px`, render a 3-column layout: sticky left rail (`220px`: `Qafia` wordmark, tagline, `Home` active link, `Explore`/`Write`/`Notifications` visually disabled `"Soon"` slots, authenticated `Profile` -> `/u/:username` & `Settings` -> `/settings` links, disabled `Admin` `"Soon"` slot rendered **only** when `user.role === "admin"`, authenticated user mini-card with avatar/initials + Sign out, or guest `Sign in`/`Join` links), center column (`max-w-[680px]`), and sticky right rail (`300px`: disabled quick-search slot, live language pills from `GET /api/v1/languages` with `lang`/`dir`, upcoming Trending/Writers card, Appearance quick switcher syncing to `PATCH /users/me` when authenticated, compact `/terms` + `/privacy` footer). At `< 1024px`, render sticky top bar (wordmark, auth/profile/settings actions, theme toggle) + fixed bottom bar (`Home`, disabled `Explore`, disabled `Write`, `Profile` -> `/u/:username` or `/login`) with `>= 44x44px` (`min-h-11 min-w-11`) touch targets. Keep sticky `UnverifiedEmailBanner` intact. |
| **R2** | **Public Profile (`/u/:username`) & 4 Explicit UI States:** Accessible to guests and authenticated users via `GET /api/v1/users/{username}`. Displays cover banner (or subtle fallback), avatar (or initials fallback), `displayName`, `@username`, `bio` (`white-space: pre-wrap`, `break-words`, `bidi-plaintext`), `location`, joined month/year, `influences` pills, `selectedLanguages` badges (explicit `lang`/`dir`, text `"Primary"` marker on `primaryLanguage`), stats (`poemsCount`, `followersCount`, `followingCount`), and accessible `Poems` / `Collections` tabs (honest empty states; **no** private Likes tab). Owner sees `"Edit profile"` link to `/settings`; non-owner sees non-interactive/deferred social action note (no fake Follow/Block/Report toggles). Must render 4 states: **Loading** (`aria-busy="true"` structural skeleton), **Populated**, **Not-Found** (`404` clean message + `"Back to Home"` link), and **Error** (safe `extractApiErrorMessage` text + `"Retry"` button). Never renders `email` or private fields. |
| **R3** | **Protected `/settings` Route & Tab Navigation:** Wrapped in `RequireAuth`: shows loading skeleton (`aria-busy="true"`) while `auth.status === "loading"` (zero flash redirect); redirects unauthenticated users to `/login?next=/settings`. Renders accessible `role="tablist"` synced with `?tab=profile\|languages\|security\|appearance` (unknown/omitted values default to `profile`): `Profile & Media`, `Languages`, `Account & Security`, `Appearance`. |
| **R4** | **Settings — Profile & Username Forms:** Profile form edits `displayName` (`1–60` chars), `bio` (`0–300` chars with live `N/300` counter and `bidi-plaintext`), `location` (`0–100` chars), and `influences` (`0–10` tags, `1–50` chars each, add/remove chip controls) via `PATCH /api/v1/users/me`. Separate Username form validates `^[a-z0-9_]{3,30}$` (lowercased) via `PATCH /api/v1/users/me/username`, disables submit when unchanged, and maps `409 USERNAME_TAKEN` and `422 VALIDATION_ERROR` field messages inline. Both update `AuthProvider.user`, invalidate `["profile", username]` (both old and new handles on rename), and display inline success feedback. |
| **R5** | **Settings — Presigned S3 Avatar & Cover Upload:** Client pre-validates MIME (`image/jpeg`, `image/png`, `image/webp`) and size (`avatar <= 2 MB`, `cover <= 5 MB`, `size > 0`) before any network call. Executes: (1) `POST /api/v1/media/presign` (`purpose`, `contentType`, `sizeBytes`); (2) direct `fetch(uploadUrl, { method, headers, body: file })` **without** `Authorization` header or `credentials: "include"`; (3) `POST /api/v1/media/{mediaId}/confirm`. Shows uploading indicator, updates `AuthProvider.user` (`avatarUrl`/`coverUrl`) + live preview + invalidates `["profile", username]` on confirm, resets file input, and surfaces safe human-readable errors on client check, presign, S3 PUT, or confirm failure. |
| **R6** | **Settings — Languages Tab:** Reuses `LanguagePreferencesFields` (`1–5` `selectedLanguages`, `primaryLanguage` constrained to `selectedLanguages`), displays read-only `Interface language: English (MVP)`, submits `PUT /api/v1/users/me/languages`, updates `AuthProvider.user` + invalidates `["profile", username]`, and shows inline success/error feedback. |
| **R7** | **Settings — Account & Security Tab:** Displays account `email` + explicit text/badge verification status (`Verified` / `Unverified` + `"Resend verification email"` button calling `POST /api/v1/auth/resend-verification`, refreshing user if `alreadyVerified`). Change Password form (`currentPassword`, `newPassword` `8–128` UTF-8 bytes, confirm password match) submits `POST /api/v1/auth/change-password`, calls `setSession(data)` with rotated session on `200`, clears inputs, and renders inline success/error alerts. Danger Zone Hybrid Account Deletion requires explicit acknowledgment checkbox + step-up verification (default: `password`; optional `"Confirm with Google instead"` toggle when `VITE_GOOGLE_CLIENT_ID` is configured -> captures fresh `googleIdToken`) -> calls `DELETE /api/v1/users/me`; on `204`, calls `clearLocalSession()` (clears in-memory token, user, and TanStack Query cache without calling `/auth/logout`) and navigates to `/`. |
| **R8** | **Settings — Appearance Tab & Persistence:** `Light` / `Dark` / `System` controls apply theme immediately via `ThemeProvider` (`html[data-theme]` + `localStorage`) and persist via `PATCH /api/v1/users/me` `{ theme }`. On `200`, updates `AuthProvider.user` and shows saved feedback; on error, reverts `ThemeProvider` to previous theme and shows inline `role="alert"` error. |
| **R9** | **Design Tokens & Accessibility Floor:** Zero raw hex literals or default Tailwind color classes (`bg-gray-*`, `text-amber-*`, etc.) in `apps/web/src/`; semantic tokens from `apps/web/src/index.css` only. Semantic landmarks (`<main>`, `<nav>`, `<article>`), `role="tablist"`/`role="tab"`/`aria-selected`/`role="tabpanel"`, `aria-invalid`/`aria-describedby` on form errors, `>= 44x44px` mobile touch targets, state never communicated by color alone, explicit `lang`/`dir` + `.bidi-plaintext` on multilingual content. |
| **R10** | **Automated Quality Gate:** All existing and new Vitest tests pass, and `make check` (`golangci-lint`, `govulncheck`, `go test -race`, `biome check`, `typecheck`, `vitest`, `pnpm audit`) exits `0`. |

### Explicit Non-Goals
- No backend Go API or PostgreSQL schema/migration changes.
- No poem or collection listing endpoints/UI (`GET /users/{username}/poems`, `GET /users/{username}/collections` belong to M1-4a/b).
- No Follow, Block, or Report mutations/modals, and no `Blocked Users` or `Notifications` settings tabs (belong to M1-5b and M1-7c).
- No third-party image cropper/uploader libraries (native `<input type="file">` + CSS `object-cover` preview only).
- Nothing from `docs/DEFERRED.md`.

---

## 2. Ordered Implementation Plan

1. **[packages/api-client/src/index.ts](file:///d:/Code/Projects/Qafia/packages/api-client/src/index.ts)**
   - Export `PublicProfile`, `PresignMedia`, and `ConfirmedMedia` type aliases from `components["schemas"]`.
2. **[apps/web/src/app/auth.tsx](file:///d:/Code/Projects/Qafia/apps/web/src/app/auth.tsx)**
   - Add `updateUser(nextUser: PrivateUser)` (updates `user` + syncs `ThemeProvider` when `theme` is valid) and `clearLocalSession()` (clears token ref, state, and `queryClient.clear()`) to `AuthContextValue`.
   - Export `RequireAuth` route guard (skeleton while `loading`, `<Navigate to="/login?next=..." replace />` while `unauthenticated`).
3. **[apps/web/src/features/auth/AuthPrimitives.tsx](file:///d:/Code/Projects/Qafia/apps/web/src/features/auth/AuthPrimitives.tsx)**
   - Add `current_password: "currentPassword"` to `FIELD_KEY_ALIASES` so Change Password field errors map cleanly.
4. **[apps/web/src/app/shell.tsx](file:///d:/Code/Projects/Qafia/apps/web/src/app/shell.tsx)**
   - Upgrade desktop left rail (`220px`), right context rail (`300px`), mobile top bar, and mobile bottom bar (`Home`, `Explore`, `Write`, `Profile`) per **R1** and `specs/ui-ux.md` §3.
   - Keep `UnverifiedEmailBanner` and right-rail Appearance quick toggle intact (syncing theme via `PATCH /users/me` when authenticated).
   - Ensure right-rail language pills handle `useLanguagesQuery()` loading/error silently without breaking isolated route tests (e.g., `/terms`, `/privacy`).
5. **`apps/web/src/features/profile/ProfilePage.tsx`** *(create)*
   - Implement `/u/:username` public profile with `GET /api/v1/users/{username}`, 4 explicit states (`Loading`, `Populated`, `Not-Found`, `Error + Retry`), cover/avatar fallbacks, RTL-safe bio, language badges, influences chips, stats, owner `"Edit profile"` link, and `Poems`/`Collections` tabs per **R2**.
6. **`apps/web/src/features/settings/ProfileMediaTab.tsx`** *(create)*
   - Implement Avatar (`<= 2 MB`) & Cover (`<= 5 MB`) presign -> direct S3 `PUT` -> confirm flow (**R5**), Profile Details form (`displayName`, `bio` + counter, `location`, `influences` chips -> `PATCH /users/me`), and Username form (`PATCH /users/me/username`) (**R4**).
7. **`apps/web/src/features/settings/AccountSecurityTab.tsx`** *(create)*
   - Implement Email verification status & resend (`POST /auth/resend-verification`), Change Password (`POST /auth/change-password` -> `setSession`), and Danger Zone Hybrid Account Deletion (`DELETE /users/me` with password default + optional Google step-up toggle -> `clearLocalSession` + navigate `/`) (**R7**).
8. **`apps/web/src/features/settings/SettingsPage.tsx`** *(create)*
   - Implement `/settings` header, `?tab=` synced accessible tablist (`Profile & Media`, `Languages`, `Account & Security`, `Appearance`), `Languages` tab (`PUT /users/me/languages`, **R6**), and `Appearance` tab (`PATCH /users/me` with rollback on error, **R8**).
9. **[apps/web/src/App.tsx](file:///d:/Code/Projects/Qafia/apps/web/src/App.tsx)**
   - Register `<Route path="/u/:username" element={<ProfilePage />} />` and `<Route path="/settings" element={<RequireAuth><SettingsPage /></RequireAuth>} />`.
10. **[apps/web/src/App.test.tsx](file:///d:/Code/Projects/Qafia/apps/web/src/App.test.tsx) & `apps/web/src/features/profile/profile-settings.test.tsx`** *(modify / create)*
    - Update shell assertions in `App.test.tsx` (guest/authenticated/admin nav, mobile bottom bar, right rail) and add comprehensive tests covering `/u/:username` and all 4 `/settings` tabs.
11. **Spec docs check:** No changes needed to `specs/architecture.md`, `specs/ui-ux.md`, or `specs/codebase-map.md` (no new top-level folders or entry files outside `apps/web/src/features/`).

---

## 3. Verification Checklist

### Automated Unit & Component Tests (`pnpm --filter web test`)
- [ ] **Shell nav (`App.test.tsx`):**
  - Guest sees `Home`, `Sign in`, `Join`, disabled `Explore`/`Write` slots, right-rail language pills, Appearance toggle, and `/terms` + `/privacy` footer; `Admin` slot hidden.
  - Authenticated user sees `Profile` (`/u/:username`), `Settings` (`/settings`), user mini-card, and mobile bottom `Profile` -> `/u/:username`; `Admin` slot hidden for `role: "user"` and visible (disabled `"Soon"`) for `role: "admin"`.
- [ ] **Public Profile (`/u/:username`):**
  - **Loading:** renders skeleton with `aria-busy="true"`.
  - **Populated:** renders cover, avatar (and initials fallback when null), `displayName`, `@username`, `bio` with `.bidi-plaintext`, `location`, joined date, `influences`, `selectedLanguages` with `lang`/`dir` + `"Primary"` indicator, stats, and `Poems`/`Collections` tab switch (no Likes tab, no `email`).
  - **Owner vs Visitor:** owner sees `"Edit profile"` link to `/settings`; non-owner does not.
  - **Not-Found (`404`):** renders `"Poet not found"` + `"Back to Home"` link (not generic error alert).
  - **Error (`503`/network):** renders safe `role="alert"` message without raw JSON/codes and recovers on `"Retry"`.
- [ ] **Settings Guard & Tabs (`/settings`):**
  - Redirects unauthenticated user to `/login?next=%2Fsettings`; shows loading skeleton while `status === "loading"`.
  - Switches tabs (`profile`, `languages`, `security`, `appearance`) and syncs `?tab=` query param.
- [ ] **Settings — Profile & Username:**
  - Saves `displayName`, `bio`, `location`, `influences` via `PATCH /api/v1/users/me` and updates shell display name.
  - Enforces client limits (`bio <= 300`, `influences <= 10`) and maps `422` field errors inline.
  - Renames username via `PATCH /api/v1/users/me/username`, maps `409 USERNAME_TAKEN` inline, and updates `@username` in shell on success.
- [ ] **Settings — Presigned Media Upload:**
  - Rejects invalid MIME (`image/gif`) and oversized files (`> 2 MB` avatar, `> 5 MB` cover) client-side with zero API calls.
  - Runs `POST /media/presign` -> direct `PUT` to `uploadUrl` (asserts no `Authorization` header sent to S3) -> `POST /media/{mediaId}/confirm`, updating avatar/cover preview and auth user.
  - Surfaces safe inline errors when presign, S3 PUT, or confirm (`422` magic-byte failure) fails.
- [ ] **Settings — Languages, Security & Appearance:**
  - Saves `PUT /api/v1/users/me/languages` and updates auth user.
  - Resends verification email for unverified user via `POST /auth/resend-verification`.
  - Changes password via `POST /auth/change-password`, applies rotated `SessionDTO` via `setSession`, clears inputs, and surfaces `401`/`422` errors.
  - Deletes account via `DELETE /api/v1/users/me` (password flow + Google step-up toggle flow), clears auth session & query cache, and redirects to `/`.
  - Switches theme via `PATCH /api/v1/users/me` `{ theme }`, updates `html[data-theme]`, and reverts + alerts on API error.

### Static, Token & Full Gate Checks
- [ ] Verify zero raw hex color literals (`#[0-9a-fA-F]{3,8}`) or default Tailwind color classes (`bg-gray-`, `text-slate-`, `bg-amber-`, etc.) in `apps/web/src/**/*.tsx`.
- [ ] Run `make check` in the current turn and confirm all Go + Web checks pass with exit code `0`.

### Optional Live Browser Smoke Verification (Reconnaissance-First)
1. Start local stack (`make up`) and wait until `GET http://localhost:8080/readyz` returns `200` and `http://localhost:5173` loads cleanly with network idle.
2. Inspect rendered DOM landmarks (`<nav>`, `<main>`, `<aside>`), focus rings, and viewport widths (`1280px` desktop 3-column and `390px` mobile top+bottom bars) before asserting selectors.
3. Verify end-to-end: log in -> navigate to `/u/:username` -> click `"Edit profile"` -> upload a valid PNG avatar to MinIO via presign/PUT/confirm -> reload `/u/:username` and verify image renders -> toggle Dark/Light in `/settings?tab=appearance` -> verify persistence across reload.
