## Environment & Toolchain Contract
- **OS & Shell:** Windows PowerShell (pwsh / PS 5.1 -- avoid bash-only syntax; use LF line endings for Docker/Linux scripts).
- **Git:** Default branch `master`; merge feature branches with `git merge --no-ff` and delete with `git branch -d`.
- **Tool Paths:** Go/Scoop shims live in `~/go/bin` and `~/scoop/shims` (prepend to `PATH` if missing in subshell).
- **Verification:** Full gate is `make check` (`golangci-lint`, `govulncheck`, `go test -race ./...`, web `biome`, `tsc`, `vitest`, `pnpm audit`). Iterate with `go test -race ./internal/<pkg>` (API) or `pnpm --filter web test` (Web).
- **Runtime & MCP:** Docker Compose (`make up` / `docker compose down`) + `chrome-devtools-mcp` (call tools directly, never via browser subagent) for UI routes/forms/auth/media flows only. Skip MCP on pure Go/logic slices.
# Qafia — Project Engineering Guardrails

## Sources of Truth (Read Before Planning or Coding)
- Read `specs/codebase-map.md` and `specs/lessons.md` before repo-wide searches or debugging.
- Authoritative specs: `specs/vision.md`, `specs/architecture.md`, `specs/data-model.md`, `specs/api-contract.md`, `specs/ui-ux.md`, `specs/roadmap.md`.
- Whenever an endpoint or SQL schema changes, run `make gen` so `sqlc`, `openapi.yaml`, and `packages/api-client` stay 100% synced.

## Always
- Follow the exact locked stack: Go 1.23+ (`chi`, `huma/v2`, `pgx/v5`, `sqlc`, `golang-migrate`, `asynq`, `slog`, `testcontainers-go`), PostgreSQL 16, Redis 7, MinIO/S3, Mailpit/Resend, React 19 + Vite + TypeScript (`strict: true`) + Tailwind CSS v4 + React Router v7 + TanStack Query + Biome.
- Keep `internal/textnorm` and `internal/prosody` pure Go packages with zero database or network imports.
- Enforce server-side authorization (ownership, `email_verified`, `role`, bidirectional `blocks`) inside service logic on every route; never trust client-supplied `authorId`, `role`, or counter fields.
- Update denormalized social counters atomically inside the same SQL transaction as the insert/delete (`ON CONFLICT DO NOTHING RETURNING 1`).
- Use semantic theme tokens from `apps/web/src/index.css` (`@theme inline`) for all UI components in `apps/web`.
- Run `make check` in the current turn before claiming any slice passes, and report real command output.
- Enforce the 3-strike stop-loss: if the same error or test fails 3 consecutive attempts, stop immediately and report the error, attempts, and root-cause hypotheses.

## Ask First Before
- Modifying `specs/data-model.md` or creating new SQL migrations outside the approved slice spec.
- Adding external Go or npm dependencies.
- Altering `docker-compose.yml`, `Makefile`, or `.github/workflows/`.
- Running destructive commands (`rm -rf`, `git reset --hard`, `git push --force`, dropping databases).

## Never
- **Never read, index, implement, stub, or create schema fields for anything in `docs/DEFERRED.md`** (Mobile app, Live Majlis, Payments/Boosts, Facebook OAuth, AI Authenticity Detector, full UI i18n, Persian).
- Never store JWTs or refresh tokens in `localStorage` or `sessionStorage` (access token in memory only; refresh token in `HttpOnly` cookie only).
- Never store Base64 images in PostgreSQL (use presigned S3 upload + server-side magic-byte check).
- Never call Gemini synchronously inside an HTTP request handler or expose `GEMINI_API_KEY` to `apps/web`.
- Never return `password_hash`, `email` (on public profiles), or raw stack traces in API responses, and never print `.env` values.
- Never read lockfiles (`pnpm-lock.yaml`, `go.sum`), `node_modules/`, `dist/`, or merged past folders in `specs/features/`.
- Never weaken test assertions, skip failing tests, suppress TypeScript/Go linter errors, or refactor untouched files.
- Never use raw hex color literals or default Tailwind palette classes (e.g., `bg-gray-900`, `text-amber-500`) in `apps/web` UI components—always use semantic tokens from `apps/web/src/index.css`.