# M1-7c — Web Notifications, Live SSE & AI Panels UI

## Assumptions
- **Depends on M1-7a & M1-7b API contracts:** Consumes the generated OpenAPI operations (`notifications-list`, `notifications-mark-read`, `notifications-mark-all-read`, `notifications-get-preferences`, `notifications-update-preferences`, `events-create-ticket`, `poems-request-ai-analysis`, `ai-generate-draft`, `ai-get-job`, `ai-list-jobs`) and `@qafia/api-client` DTO aliases exported by M1-7a and M1-7b (`Notification`, `NotificationActor`, `NotificationMetadata`, `MarkNotificationRead`, `MarkAllNotificationsRead`, `NotificationPreferences`, `SSETicket`, `AIAnalysis`, `PoemAnalysisResponse`, `AIGeneratedDraft`, `AIJob`, `AIQuotaWindow`, `AIQuotaSummary`, `AIJobCompletedEvent`), plus raw `EventSource` against `${normalizeApiBaseUrl(baseUrl)}/api/v1/events/stream?ticket=...`.
- **Zero new npm dependencies:** Uses browser-native `EventSource`, TanStack Query, React Router v7, and existing Ink & Parchment semantic tokens in `apps/web/src/index.css`.
- **SSE reconnect & fallback resilience:** `SSEProvider` always fetches a fresh single-use 30s ticket via `POST /api/v1/events/ticket` before opening or reconnecting `EventSource` (bounded exponential backoff `1s -> 2s -> 4s -> 8s -> max 30s`, paused when tab hidden/offline). Active AI analysis/generation UIs subscribe to SSE `ai_job_completed` AND fall back to polling `GET /api/v1/ai/jobs/{jobId}` every `3s` if the SSE stream is not connected, so job completion never stalls.
- **Editor overwrite guard:** Inserting an AI-generated draft in `/write` when the editor already has non-empty unsaved title or content prompts an inline confirmation (`"Replace current draft?"`) before overwriting; empty editors insert immediately.
- **Additive settings tab integration:** Adds the `Notifications` tab (`?tab=notifications`) to `SettingsPage.tsx` without removing or breaking existing tabs (including `Blocked Users` if M1-5b has already merged).
- **Strict design & guardrail compliance:** Semantic theme tokens only (no raw hex literals or default Tailwind palette classes), explicit `lang`/`dir`/`bidi-plaintext`/`whitespace-pre-wrap` on multilingual poem/notification content, 4 explicit UI states on every data-driven view, and zero AI authenticity/detector UI.

## Requirements

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| R1 | **`SSEProvider` & Live Unread Badge** | `apps/web/src/app/sse.tsx` mounts inside `AuthProvider` in `providers.tsx` (with `disableSSE` test prop). Connects only when `auth.status === "authenticated"`, closes cleanly on logout. Fetches initial `unreadCount`, obtains single-use ticket (`POST /events/ticket`), opens `EventSource` on `/events/stream?ticket=...`, handles `notification` (updates `unreadCount` + invalidates `["notifications"]`) and `ai_job_completed` (notifies subscribers + invalidates `["poem", poemId]` and `["ai-jobs"]`), reconnects with fresh ticket and bounded backoff. Desktop left rail replaces `"Notifications Soon"` with active `/notifications` NavLink + live unread badge (`99+` cap, accessible label); mobile top bar adds Notifications bell link (`>= 44x44px`) with live unread badge. |
| R2 | **`/notifications` Screen** | Protected `<RequireAuth>` route in `App.tsx`. Implements all 4 states: Loading skeleton, Populated cursor-paginated list (`Load more`), Empty state (1-line copy + CTA link), Error state (`error.message` + Retry). Renders all 7 notification types (`poem_liked`, `comment_created`, `comment_replied`, `comment_liked`, `poem_reposted`, `user_followed`, `ai_job_completed`) with `actor` (`avatarUrl`, `displayName`, `@username`) or AI label when `actor` is null, relative `createdAt`, unread indicator (`readAt === null` via text/dot + typography, never color-only), deterministic target deep-link (`poem_liked`/`poem_reposted` -> `/p/${targetId}`; `comment_created`/`comment_replied`/`comment_liked` -> `/p/${metadata.poemId}#comments`; `user_followed` -> `/u/${actor.username}`; `ai_job_completed` -> `/p/${metadata.poemId}` when `metadata.poemId` present else `/write`), per-item mark-read (`POST /notifications/{id}/read` -> `data.notification` + `data.unreadCount`), and `"Mark all read"` (`POST /notifications/read-all` -> `data.unreadCount`) synced immediately with `SSEProvider.unreadCount`. |
| R3 | **`/settings` Notifications Tab** | Adds `Notifications` tab (`?tab=notifications`) in `SettingsPage.tsx`. Loads `GET /notifications/preferences` (Loading skeleton, Populated switches, Error + Retry) and renders 7 accessible `role="switch"` controls (`>= 44px` hit target) for `poemLiked`, `commentCreated`, `commentReplied`, `commentLiked`, `poemReposted`, `userFollowed`, `aiJobCompleted`, persisting updates via `PATCH /notifications/preferences` with inline status/error feedback. |
| R4 | **AI Analysis Panel on `/p/:poemId`** | Rendered on `PoemReaderPage.tsx` below `ProsodyPanel` (and above `CommentsSection`). Shows structured literary analysis (`AIAnalysis`: `form`, `style`, `themes`, `rhymeScheme`, `meter`, `stanzaPattern`, `insights`, `analyzedAt`) when present; shows non-color-only warning badge (`"Outdated — poem edited since analysis"`) + `"Re-analyze"` button when `isStale === true`; shows clean empty state + `"Analyze with AI"` button (verified users) or sign-in/verify prompt (guests/unverified) when absent. Handles `POST /poems/{poemId}/ai-analysis` (`PoemAnalysisResponse`) `200` cached instant display (`data.cached && data.analysis`), `202` queued live progress (`data.job.id`) via SSE `ai_job_completed` (`3s` poll fallback on `GET /ai/jobs/{jobId}` reading `data.analysis` / `data.errorMessage`), `409 AI_JOB_IN_PROGRESS`, `429 AI_QUOTA_EXCEEDED`, and job failure + Retry. Shows remaining daily analysis quota (`quota.analysis.remaining` of `quota.analysis.limit` from `GET /ai/jobs`) for signed-in users. Zero authenticity/detector fields. |
| R5 | **AI Draft Drawer in `/write` & `/write/:poemId`** | Accessible slide-over drawer (`AIDraftDrawer.tsx`) opened from `WritePoemPage.tsx` toolbar (`Escape` closes). Form collects `topic` (3–300 chars), `language` (`en\|ur\|tr\|bn\|ar`, defaulting to current editor language), optional `style`, `mood`, `length` (`short\|medium\|long`), and displays remaining daily draft quota (`quota.generate.remaining` of `quota.generate.limit` from `GET /ai/jobs`). Blocks submission with clear inline notice if email unverified. Submits `POST /ai/generate` (`AIJob`), tracks `data.id` via SSE `ai_job_completed` (with `3s` poll fallback on `GET /ai/jobs/{jobId}` reading `data.draft`: `{ title, content, language }`), previews completed draft with explicit `lang`, `dir`, `poemFontClass`, and `whitespace-pre-wrap`, supports `"Insert into editor"` (applying `draft.title`, `draft.content`, and `draft.language` with inline overwrite confirmation if editor is non-empty) and `"Discard"`, and handles `409`/`429`/failure with Retry. |
| R6 | **Typed API Client Consumption & Accessibility** | Consumes the `@qafia/api-client` aliases exported in M1-7a & M1-7b with zero `any`/`unknown` casts. All new UI passes WCAG AA contrast in Light & Dark themes, keyboard navigation (`2px` focus rings), `>= 44x44px` mobile touch targets, semantic tokens only, and RTL/Nastaliq rendering (`dir="rtl"`, `line-height: 2.35` via `poemFontClass`) for Urdu/Arabic drafts. |

## Non-Goals
- No backend API/worker changes (covered in M1-7a and M1-7b).
- No browser Push API / Service Worker notifications.
- No streaming token-by-token LLM output (contract is async job completion via SSE).
- No AI authenticity score or Parking Lot features from `docs/DEFERRED.md`.

## Ordered Implementation Plan
1. **Verify `@qafia/api-client` Exports:** Confirm all M1-7a and M1-7b aliases (`Notification`, `NotificationActor`, `NotificationMetadata`, `MarkNotificationRead`, `MarkAllNotificationsRead`, `NotificationPreferences`, `SSETicket`, `AIAnalysis`, `PoemAnalysisResponse`, `AIGeneratedDraft`, `AIJob`, `AIQuotaWindow`, `AIQuotaSummary`, `AIJobCompletedEvent`) are exported in `packages/api-client/src/index.ts` (matching `specs/api-contract.md` §8–§9).
2. **SSE Provider & App Shell Integration:**
   - Create `apps/web/src/app/sse.tsx` (`SSEProvider`, `useSSE`, ticket fetch, `EventSource` lifecycle, exponential backoff reconnect, `notification` + `ai_job_completed` dispatch).
   - Update `apps/web/src/app/providers.tsx` to wrap children in `<SSEProvider disableSSE={disableSSE}>` inside `<AuthProvider>`.
   - Update `apps/web/src/app/shell.tsx` to replace the desktop disabled Notifications slot with an active `/notifications` NavLink + live unread badge, and add the mobile top-bar Notifications bell + badge.
   - Update `apps/web/src/App.tsx` to register protected `/notifications` route.
3. **Notifications Screen & Settings Tab:**
   - Create `apps/web/src/features/notifications/NotificationsPage.tsx` (4 states, cursor pagination, 7 notification renderers, per-item mark-read, mark-all-read).
   - Create `apps/web/src/features/settings/NotificationsTab.tsx` (7 preference switches with loading/error/save states) and wire into `apps/web/src/features/settings/SettingsPage.tsx`.
4. **AI Reader Panel & Editor Draft Drawer:**
   - Create `apps/web/src/features/poem/AIAnalysisPanel.tsx` and mount in `apps/web/src/features/poem/PoemReaderPage.tsx`.
   - Create `apps/web/src/features/editor/AIDraftDrawer.tsx` and add `"AI Draft"` toolbar trigger + draft insertion handler in `apps/web/src/features/editor/WritePoemPage.tsx`.
5. **Docs & Tests:**
   - Add Vitest suites:
     - `apps/web/src/features/notifications/notifications.test.tsx` (SSE live badge increment + reconnect with fresh ticket, `/notifications` 4 states + mark-read/read-all, `/settings?tab=notifications` preference toggles).
     - `apps/web/src/features/poem/ai-analysis.test.tsx` (cached `200`, queued `202` -> SSE completion, fallback poll, stale badge + re-analyze, `409`/`429`/error states, guest/unverified gates).
     - `apps/web/src/features/editor/ai-draft.test.tsx` (form validation, `202` -> SSE completion, RTL Urdu preview `lang="ur" dir="rtl"`, overwrite confirmation guard, quota/error handling).
   - Update `specs/roadmap.md` (`[x]` on M1-7c after passing).

## Verification Checklist
- **Targeted iteration checks:**
  - `pnpm --filter web test`
  - `pnpm --filter web typecheck`
  - `pnpm --filter web biome check`
- **Final gate command:** `make check` (full Go + Web lint, typecheck, tests, vulnerability audits).
- **Runtime / MCP smoke check:** **Warranted** — boot full Docker Compose stack (`make up`) and verify directly with `chrome-devtools-mcp`:
  1. Sign in as verified user -> verify SSE ticket issued (`POST /events/ticket` `201`) and `/events/stream` connected with zero console errors.
  2. Trigger a notification (e.g., second user likes poem) -> verify live unread badge updates in shell without page reload, open `/notifications`, test mark-read and mark-all-read.
  3. Open `/settings?tab=notifications` -> toggle a preference, reload, confirm persistence.
  4. Open `/p/:poemId` -> trigger AI Analysis panel (verify queued/completed or safe error state if `GEMINI_API_KEY` unset, plus stale badge after poem edit).
  5. Open `/write` -> open AI Draft drawer, verify validation, RTL preview rendering, and light/dark + mobile (`390px`) layout cleanliness.
- **Minimal manual checks:** Confirm zero raw hex/Tailwind palette classes in diff, zero console/network errors during smoke check, and clean teardown (`docker compose down`).
