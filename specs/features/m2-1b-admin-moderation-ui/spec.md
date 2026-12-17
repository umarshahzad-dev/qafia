# M2-1b — Web Admin Moderation UI

- **Branch:** `feat/m2-1b-admin-moderation-ui`
- **Scope:** Role-gated `/admin/reports` moderation console and conditional `Admin` navigation wiring for the 6 admin endpoints shipped in M2-1a.

---

## 1. Assumptions, Requirements & Non-Goals

### Assumptions
- **Zero backend/schema/codegen changes:** All 6 endpoints (`/api/v1/admin/reports`, `/reports/{reportId}/resolve`, `/poems/{poemId}/visibility`, `/comments/{commentId}/visibility`, `/users/{userId}/status`, `/audit-logs`) and TS types (`AdminReport`, `AdminAuditLog`, `AdminPoemVisibility`, `AdminCommentVisibility`, `AdminUserStatus`, `AdminUserRef`, `AdminReportTarget`) are already exported from `@qafia/api-client`.
- **Session-scoped query cache:** Every admin TanStack Query key includes `user?.id` (`["admin", user.id, "reports", status]` and `["admin", user.id, "audit-logs", action, targetType]`) so admin report/audit caches are never shared across sessions.
- **Single reusable action modal:** Reuse `apps/web/src/features/social/ModalFrame.tsx` inside one `AdminActionModal` for all reason-requiring moderation actions (resolve/dismiss report, hide/unhide poem, hide/unhide comment, suspend/unsuspend user).
- **Single-purpose atomic actions:** Moderating content or user status from a report card passes `reportId` for audit traceability and refreshes live target state without auto-closing the report; admins explicitly click `Resolve` or `Dismiss`.
- **Safe OpenAPI error extraction:** Per `specs/lessons.md`, extract runtime errors from `openapi-fetch` results via an `object`-typed helper (`"error" in result`) feeding `extractApiErrorDetail` / `extractApiErrorMessage` without `as any` casts, and defensively guard nullable nested DTOs (`reporter`, `resolvedBy`, `admin`, `target.poem?.author`, `target.comment?.author`).
- **Mobile reachability & overflow safety:** Show conditional `Admin` nav link in both desktop left rail and mobile top header when `user.role === "admin"`, and wrap/adapt the Audit Log table so `390px` viewports never experience page-level horizontal overflow.

### Requirements

| ID | Requirement & Measurable Pass/Fail Criteria |
| --- | --- |
| **R1** | **Role-Gated Route & Navigation:** `RequireAdmin` guards `/admin/reports`: shows loading skeleton while `auth.status === "loading"`, redirects unauthenticated users to `/login?next=%2Fadmin%2Freports`, and renders an inline `403 Access Denied` panel (with a `Back to Home` link to `/`) for authenticated non-admin users (`user.role !== "admin"`). Desktop left rail replaces the disabled `Admin` ("Soon") slot with `<NavLink to="/admin/reports">Admin</NavLink>` and mobile top header adds `<Link to="/admin/reports">Admin</Link>` strictly when `user.role === "admin"`. |
| **R2** | **Top-Level Section Tabs (`Reports` \| `Audit Log`):** `/admin/reports` exposes two accessible tabs synced to `?tab=reports\|audit-logs` (default `reports`), keeping the center column (`max-w-[680px]`) uncluttered and fetching audit logs only when the `Audit Log` tab is active. |
| **R3** | **Report Queue, Status Tabs & Cursor Pagination:** Under `Reports`, render 3 status tabs (`Open`, `Resolved`, `Dismissed`) querying `GET /api/v1/admin/reports?status=<status>&limit=20&cursor=` with query key `["admin", user.id, "reports", status]`. When `pagination.hasMore === true` and `pagination.nextCursor` is non-empty, render a `Load more` button that appends the next page without duplicates. |
| **R4** | **Multilingual Report Card & Target Preview:** Each report card displays status badge (icon/text + semantic color), report `reason`, optional `details`, created/resolved timestamps, reporter `@username` (or `"Deleted user"` if null), resolver `@username` + `resolutionNote` (when closed), and live target preview: (a) `poem`: title, `contentExcerpt` with explicit `lang`, `dir` (`poemDirection`), per-script font class (`poemFontClass`), `.bidi-plaintext`, `whitespace-pre-wrap`, visibility/status badges, author `@username`, and link to `/p/:poemId`; (b) `comment`: body with `.bidi-plaintext` + `whitespace-pre-wrap`, hidden/anonymized badges, author `@username`, and link to `/p/:poemId`; (c) `user`: `@username`, `displayName`, role/status badges, `poemsCount`, and link to `/u/:username`; (d) `target.exists === false`: explicit `"Target deleted"` notice. |
| **R5** | **Resolve & Dismiss Report Modal:** Reports with `status === "open"` expose `Resolve` and `Dismiss` triggers opening `AdminActionModal`. Submitting validates a trimmed moderation reason (`1–500` chars, live character counter), calls `POST /api/v1/admin/reports/{reportId}/resolve` with `{ resolution: "resolved" \| "dismissed", reason }`, keeps the modal open with inline field/API error text on failure, and closes + invalidates `["admin", user.id]` queries on success. |
| **R6** | **Hide / Unhide Poem & Comment Controls:** When `target.exists === true`, poem reports expose `Hide Poem` / `Unhide Poem` (based on `target.poem.isHidden`) and comment reports expose `Hide Comment` / `Unhide Comment` (based on `target.comment.isHidden`) across all report status tabs so actions remain reversible. Submitting via `AdminActionModal` requires a `1–500` char reason, passes `reportId: report.id`, calls `POST /api/v1/admin/poems/{poemId}/visibility` or `POST /api/v1/admin/comments/{commentId}/visibility`, surfaces errors inline, and invalidates `["admin", user.id]` queries on success. |
| **R7** | **Suspend / Unsuspend User Control:** Expose `Suspend User` / `Unsuspend User` (based on live user `status`) on user reports (`target.exists && target.user`) and on poem/comment reports when `target.exists` and the content author exists. Hide or omit the button when target `role === "admin"` or `id === currentUser.id` (matching backend `403 FORBIDDEN`). When suspending, `AdminActionModal` displays a clear caution that all active refresh sessions and live SSE connections will be revoked immediately. Submitting calls `POST /api/v1/admin/users/{userId}/status` with `{ status, reason, reportId: report.id }` and invalidates `["admin", user.id]` queries on success. |
| **R8** | **Immutable Audit Log Table & Mobile Overflow Safety:** Under `Audit Log`, query `GET /api/v1/admin/audit-logs?limit=20&cursor=&action=&targetType=` with query key `["admin", user.id, "audit-logs", action, targetType]`. Provide `Action` filter (All + 8 enum values) and `Target type` filter (`All`, `poem`, `comment`, `user`, `report`), cursor `Load more` pagination, and an immutable read-only table displaying timestamp, admin `@username` (or `"Deleted admin"`), human-readable action badge, target type + ID (and linked report ID if present), and reason. Prevent any page-level horizontal overflow on `390px` viewports via responsive stacked mobile cards (`< md`) and/or a bounded `overflow-x-auto` table container. |
| **R9** | **4 Explicit UI States, Semantic Tokens & Accessibility:** Both `Reports` and `Audit Log` views implement: (1) **Loading** (structural skeleton with `aria-busy="true"`), (2) **Populated**, (3) **Empty** (1-line explanation + reset/switch action), and (4) **Error** (`extractApiErrorMessage` + `Retry` button, zero raw JSON/stack traces). Use only semantic theme tokens from `apps/web/src/index.css` (zero raw hex or default Tailwind palette classes), `>= 44x44px` touch targets (`min-h-11 min-w-11`) on interactive controls, keyboard Escape/focus handling in `ModalFrame`, and text labels alongside every status color. |

### Non-Goals
- No backend Go, SQL, migration, OpenAPI, or `@qafia/api-client` changes.
- No standalone arbitrary-UUID moderation lookup form or bulk multi-select actions.
- No Moderator role, Appeals workflow, User Mute, or Admin TOTP MFA (`docs/DEFERRED.md`).
- No Playwright E2E suite (scheduled for M2-4).

---

## 2. Ordered Implementation Plan

### Spec & Doc Updates
- None required (`specs/architecture.md`, `specs/api-contract.md`, `specs/ui-ux.md`, and `specs/codebase-map.md` already cover `/admin/reports`, the 6 admin endpoints, and `apps/web/src/features/`).

### Code & Test Steps (In Order)
1. **`apps/web/src/app/auth.tsx`** — Add `RequireAdmin` component:
   - Reuse loading skeleton while `status === "loading"`.
   - Redirect unauthenticated users to `/login?next=<encoded pathname+search>` (or `/` if `accountDeleted`).
   - Render semantic `403 Access Denied` card (`role="region"` / heading + explanation + `<Link to="/">Back to Home</Link>`) when `user?.role !== "admin"`.
2. **`apps/web/src/app/shell.tsx`** — Unlock admin navigation:
   - Replace desktop left-rail disabled `Admin` ("Soon") span with `<NavLink to="/admin/reports" className={navLinkClass}><span>Admin</span></NavLink>` when `user.role === "admin"`, and remove unused `disabledNavSlotClass`.
   - Add conditional mobile top-header `<Link to="/admin/reports">` (`min-h-11 min-w-11`) when `status === "authenticated" && user?.role === "admin"`.
3. **`apps/web/src/features/admin/adminApi.ts`** — Typed admin API wrappers & query keys:
   - Export session-scoped query keys (`adminQueryRoot(userId)`, `adminReportsQueryKey(userId, status)`, `adminAuditLogsQueryKey(userId, filters)`).
   - Export typed helpers for all 6 endpoints (`fetchAdminReports`, `resolveAdminReport`, `setAdminPoemVisibility`, `setAdminCommentVisibility`, `setAdminUserStatus`, `fetchAdminAuditLogs`) with `AdminApiError` (carrying parsed `code`, `message`, `fields`) extracted via safe `"error" in result` narrowing and `Array.isArray(...)` guards.
   - Export shared label/badge metadata maps for report statuses, report reasons, and the 8 audit log actions.
4. **`apps/web/src/features/admin/AdminActionModal.tsx`** — Reusable moderation confirmation modal:
   - Wrap `ModalFrame` from `../social/ModalFrame`.
   - Support discriminated action configs (`resolveReport`, `setPoemVisibility`, `setCommentVisibility`, `setUserStatus`) with contextual title, target summary, suspension session-revocation warning when `status === "suspended"`, required reason `<textarea>` (`1–500` chars with live rune/char counter), client-side empty/max validation, inline server `error.message` / `fields.reason` rendering (`role="alert"`), and pending button state.
5. **`apps/web/src/features/admin/AdminReportCard.tsx`** — Report queue card:
   - Render status badge, report reason/details, timestamps, reporter/resolver refs, resolution note, and typed target preview reusing `poemDirection`, `poemFontClass`, `poemTitleFontClass`, `DEFAULT_LANGUAGE_NAMES` from `../../shared/poetry`.
   - Wire contextual action buttons (`Hide/Unhide Poem`, `Hide/Unhide Comment`, `Suspend/Unsuspend User` when target is non-admin and non-self, plus `Resolve` / `Dismiss` when `report.status === "open"`).
6. **`apps/web/src/features/admin/AdminAuditLogSection.tsx`** — Immutable audit log view:
   - Use `useInfiniteQuery` keyed by `adminAuditLogsQueryKey(user.id, { action, targetType })`.
   - Render `Action` and `Target type` filter selects + clear filters button.
   - Render 4 explicit UI states (`Loading` skeleton, `Error` + `Retry`, `Empty` + reset filters, `Populated` with `Load more`).
   - Prevent `390px` horizontal page overflow using a `min-w-0` container with responsive mobile cards (`md:hidden`) and an `overflow-x-auto` semantic table (`hidden md:block`) for wider viewports.
7. **`apps/web/src/features/admin/AdminReportsPage.tsx`** — Main `/admin/reports` page:
   - Sync top-level tab (`reports` | `audit-logs`) via `useSearchParams`.
   - Under `Reports`: render `Open` / `Resolved` / `Dismissed` tabs, `useInfiniteQuery` keyed by `adminReportsQueryKey(user.id, status)`, 4 explicit UI states, `AdminReportCard` list, `Load more` pagination, and shared `AdminActionModal` backed by `useMutation` that invalidates `adminQueryRoot(user.id)` and announces completion via an accessible status banner (`<output>`).
   - Under `Audit Log`: render `<AdminAuditLogSection />`.
8. **`apps/web/src/App.tsx`** — Mount `/admin/reports`:
   - Register `<Route path="/admin/reports" element={<RequireAdmin><AdminReportsPage /></RequireAdmin>} />`.
9. **`apps/web/src/App.test.tsx` & `apps/web/src/features/admin/admin.test.tsx`** — Unit & integration tests:
   - Update `App.test.tsx` admin shell assertion to verify `Admin` renders as a link to `/admin/reports` (desktop + mobile) and stays hidden for guests/regular users.
   - Add `admin.test.tsx` covering:
     - `RequireAdmin`: loading state, unauthenticated redirect to `/login?next=%2Fadmin%2Freports`, authenticated non-admin `403 Access Denied` card, admin access allowed.
     - Report queue: `open`/`resolved`/`dismissed` tabs, cursor `Load more`, RTL Urdu/Arabic poem preview (`lang`/`dir`/`.bidi-plaintext`), comment preview, user preview, deleted target (`exists: false`), and all 4 UI states (`loading`, `populated`, `empty`, `error` + Retry).
     - Moderation modals: `Resolve` & `Dismiss` with required reason validation + error retention + query invalidation; `Hide`/`Unhide Poem` & `Comment` with `reportId`; `Suspend`/`Unsuspend User` with session-revocation notice and self/admin guard.
     - Audit logs: on-demand fetch when switching to `Audit Log` tab, `action`/`targetType` filters, cursor `Load more`, and all 4 UI states.
     - Session cache isolation: switching admin `user.id` uses a distinct query key namespace.
     - All route assertions scoped to `within(screen.getByRole("main"))` per `specs/lessons.md`.

---

## 3. Verification Checklist

### Targeted Iteration Checks
- `pnpm --filter web test -- src/features/admin/admin.test.tsx src/App.test.tsx`
- `pnpm --filter web typecheck`
- `pnpm --filter web biome check`

### Final Gate Command
- `GOFLAGS='-p=2' make check` (per `specs/lessons.md` Windows `-race` memory cap; covers `golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, and `pnpm audit`).

### Runtime / MCP Smoke Check (Warranted — UI Route, RBAC & Form Flows)
- Start stack via `make up` and promote a test admin via `make promote-admin EMAIL=<admin-email>`.
- Using `chrome-devtools-mcp` directly:
  1. Sign in as a non-admin user: confirm no `Admin` nav link and visiting `/admin/reports` displays `403 Access Denied`.
  2. Sign in as the promoted admin: confirm `Admin` link appears and opens `/admin/reports`.
  3. Create/view an open report, hide target content (verify reason validation + live status flip), resolve the report, switch to `Resolved` and `Audit Log` tabs, and verify both entries appear with zero console/network errors.
  4. Verify `390px` mobile viewport on `/admin/reports` (`Reports` and `Audit Log` tabs): confirm `document.documentElement.scrollWidth <= window.innerWidth` (zero page-level horizontal overflow) and light/dark theme token contrast.
- Tear down cleanly with `docker compose down` after verification.

### Minimal Manual Checks
- None beyond the automated Vitest suite, `make check`, and `chrome-devtools-mcp` verification above.
