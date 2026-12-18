# M2-4 — Playwright E2E Critical Journeys (`make e2e`)

## Assumptions
- **Approved config/dependency changes:** Add `@playwright/test` devDependency to `apps/web/package.json` and replace the `e2e` stub in `Makefile`. `.github/workflows/ci.yml` remains untouched (`make e2e` is local/on-demand).
- **Pre-running Docker Compose stack (`1A`):** `make e2e` expects `make up` to be running (`web` on `http://localhost:5173`, `api` on `http://localhost:8080`, `mailpit` on `http://localhost:8025`, `redis` + `postgres` + `worker` healthy) and fails fast with an actionable message if unreachable.
- **Localhost-only safety guardrail:** `globalSetup`, Redis rate-limit reset (`rl:auth:*`), and `--promote-admin` helpers must parse the configured API/web base URLs and fail fast unless hostname is strictly `localhost` or `127.0.0.1`—never allowing destructive/privileged E2E helpers against non-local environments.
- **Host Chromium execution (`3A`) & Redis rate-limit isolation (`2A`):** Playwright runs on the host via `pnpm --filter web test:e2e` (Chromium only, 1 worker for deterministic shared-stack execution). `globalSetup` clears `rl:auth:*` keys in local Docker Redis (`docker compose exec -T redis redis-cli ...`) so back-to-back `make e2e` runs do not hit `429`.
- **Non-destructive unique test data:** Each run generates a unique suffix (`e2e_<ts>`) for emails, usernames, poem titles, and hashtags so existing local DB data is preserved.
- **Zero app-code changes unless a real bug is uncovered:** All 6 journeys are already implemented; only fix app code if an E2E test exposes a genuine defect.

## Requirements

| ID | Requirement | Measurable Pass/Fail Criteria |
| --- | --- | --- |
| **R1** | Harness, Safety Guardrail & `make e2e` | `globalSetup` asserts `E2E_WEB_URL` / `E2E_API_URL` hostnames are `localhost` or `127.0.0.1` (fails fast otherwise), verifies `GET /readyz` (`200`) and web `http://localhost:5173` (`200`), and clears `rl:auth:*` in local Docker Redis. `make e2e` runs `pnpm --filter web test:e2e`, exits `0` on full pass, retains traces/screenshots only on failure, and does not break `pnpm --filter web test` (Vitest), `biome check`, or `typecheck`. |
| **R2** | Auth, Mailpit Verification & Session Persistence | Register a new user via `/register`, verify unverified-email sticky banner appears, fetch verification link/token from Mailpit (`http://localhost:8025/api/v1/messages`), navigate to `/verify-email?token=...`, confirm verification succeeds and banner clears, log out, log back in via `/login`, and confirm authenticated session survives `page.reload()` via `/auth/refresh`. |
| **R3** | RTL Urdu Editor, Prosody, Reader & Share Card | Verified author writes a multi-line Urdu poem on `/write`, observes script-detection chip + live prosody preview, publishes to `/p/:poemId`, verifies `dir="rtl"` and `lang="ur"` on poem body plus rendered Prosody panel, opens Share Card modal, switches aspect ratio (`1080x1350` & `1200x630`) and theme (`Parchment` / `Charcoal Ink`), and downloads a valid PNG (`bytes > 0`, `\x89PNG` header). |
| **R4** | Social Interactions, Comments, Report & Block | Verified reader likes and reposts author's poem (counters increment), posts a top-level comment and a depth-2 reply, submits a report on the poem, then blocks the author; verifies author's poem/profile are hidden/inaccessible to reader, blocked user appears under `/settings` Blocked Users, and unblocking restores access. |
| **R5** | Discovery: Home Feeds, Explore & Multilingual Search | Reader follows author -> author's poem appears in `/` `Following` and `For You`; `/explore/ur` displays Urdu poems and hashtag filter narrows results; `/search` (after 350ms debounce) returns the Urdu poem and author across `All`, `Poems`, and `Users` tabs. |
| **R6** | Live SSE Notifications | Author holds `/` open in BrowserContext A (SSE connected) while reader in BrowserContext B likes/comments on author's poem -> author's nav unread badge updates in real time without page reload; visiting `/notifications` lists the event and marking it read clears the unread badge. |
| **R7** | Admin Report Moderation & RBAC | Non-admin navigating to `/admin/reports` is denied/redirected. Promoting an admin user via `docker compose exec -T api /app/api --promote-admin <email>` (guarded by localhost check) and logging in reveals the `Admin` nav link, displays the open report on `/admin/reports`, resolves it with a required reason, hides the reported poem (public reader sees unavailable/404), and records immutable entries in the audit log table. |

## Non-Goals
- Live Gemini AI analysis/generation E2E (requires external `GEMINI_API_KEY`; covered by M1-7b/7c tests).
- Live Google OAuth popup flow (external IdP; covered by M1-1b/1c tests).
- Firefox/WebKit matrix or visual pixel-diff snapshots.
- Any `docs/DEFERRED.md` features.

## Ordered Implementation Plan
1. **Dependencies & Tooling Config:**
   - `apps/web/package.json`: Add `@playwright/test` to `devDependencies`; add `"test:e2e": "playwright test"`. Run `pnpm install` (outside sandbox per Windows pnpm rule) and install Chromium (`pnpm --filter web exec playwright install chromium`).
   - `apps/web/vite.config.ts`: Exclude `e2e/**` from Vitest (`test.exclude`).
   - `apps/web/biome.json`: Ignore `playwright-report/**` and `test-results/**`.
   - `apps/web/tsconfig.json`: Include `playwright.config.ts` and `e2e` so `pnpm --filter web typecheck` validates E2E TypeScript strictly.
2. **Playwright Config & Safe Stack Helpers:**
   - `apps/web/playwright.config.ts`: Configure `testDir: "./e2e"`, `baseURL: process.env.E2E_WEB_URL ?? "http://localhost:5173"`, `workers: 1`, `fullyParallel: false`, `globalSetup: "./e2e/global-setup.ts"`, Chromium desktop project (`1280x800`), `trace: "retain-on-failure"`, `screenshot: "only-on-failure"`.
   - `apps/web/e2e/helpers/stack.ts`:
     - `assertLocalhostTarget(url)` (strictly allows only `localhost` / `127.0.0.1`, throws immediately otherwise).
     - `waitForStackReady()` (checks `GET /readyz` and web root; throws clear `"Run 'make up' first"` error on failure).
     - `resetLocalAuthRateLimits()` (calls `assertLocalhostTarget` first, then clears `rl:auth:*` keys in local Docker Redis).
     - `fetchMailpitVerificationToken(email)` (polls Mailpit `http://localhost:8025/api/v1/messages` and extracts `/verify-email?token=...`).
     - `promoteAdminUser(email)` (calls `assertLocalhostTarget` first, then executes `docker compose exec -T api /app/api --promote-admin <email>`).
   - `apps/web/e2e/global-setup.ts`: Calls `assertLocalhostTarget` for both web and API URLs, `waitForStackReady()`, and `resetLocalAuthRateLimits()`.
   - `apps/web/e2e/helpers/auth.ts`: Reusable helpers to register/verify/login unique test users and create isolated `BrowserContext`s.
3. **E2E Journey Specs (`apps/web/e2e/`):**
   - `01-auth.spec.ts` (R2)
   - `02-poem-rtl.spec.ts` (R3)
   - `03-social-safety.spec.ts` (R4)
   - `04-discovery.spec.ts` (R5)
   - `05-notifications-sse.spec.ts` (R6)
   - `06-admin-moderation.spec.ts` (R7)
4. **Makefile & Docs:**
   - `Makefile`: Replace `e2e` stub with `pnpm --filter web test:e2e`.
   - `specs/codebase-map.md`: Add `e2e/` to `apps/web` key entry files.

## Verification Checklist
- **Targeted iteration checks:**
  - `pnpm --filter web typecheck`
  - `pnpm --filter web biome check`
  - `pnpm --filter web test` (confirm Vitest still passes and ignores `e2e/**`)
  - Single-spec iteration: `pnpm --filter web test:e2e e2e/01-auth.spec.ts` (against running `make up` stack)
- **Runtime / E2E smoke check:**
  - Start stack (`make up`), run `make e2e` end-to-end, confirm all 6 specs (`R1..R7`) pass with 0 failures and 0 skipped tests.
  - Verify localhost guardrail unit/negative check: `E2E_API_URL=https://example.com/api/v1 pnpm --filter web test:e2e` fails fast in `globalSetup` before executing any test or Docker command.
- **Final gate:**
  - `GOFLAGS='-p=2' make check` (all Go + Web checks pass cleanly).
- **Manual checks:** None beyond `make e2e` + `make check`.
