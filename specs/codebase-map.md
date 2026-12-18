# Qafia — Codebase Map

> Keep under 80 lines. Update ONLY when top-level modules, folders, or key entry files are actually added, renamed, or removed on disk.

| Area / Domain | Folder / Path | Key Entry Files | 1-Line Responsibility |
| --- | --- | --- | --- |
| Specifications | `specs/` | `vision.md`, `architecture.md`, `data-model.md`, `api-contract.md`, `ui-ux.md`, `roadmap.md`, `lessons.md` | Authoritative zero-TBD project specs and delivery roadmap |
| Agent Rules | `./` | `AGENTS.md` | Standing engineering guardrails and verification commands |
| Infra & CI | `./` | `docker-compose.yml`, `Makefile`, `.env.example`, `render.yaml`, `README.md`, `docs/DEPLOYMENT.md`, `scripts/backup-restore-drill.sh`, `.github/workflows/ci.yml` | Local multi-service Docker stack, task runner, env contract, free-tier deploy Blueprint/runbook, backup/restore drill, and GitHub Actions CI |
| Go API & Worker | `apps/api/` | `go.mod`, `sqlc.yaml`, `openapi.yaml`, `cmd/api/main.go`, `cmd/worker/main.go`, `cmd/seed/main.go`, `cmd/bench/main.go`, `db/migrations/`, `db/queries/`, `db/queries/social.sql`, `db/queries/admin.sql`, `internal/db/`, `internal/platform/`, `internal/workerapp/`, `internal/auth/`, `internal/users/`, `internal/poems/`, `internal/social/`, `internal/discovery/`, `internal/notifications/`, `internal/ai/`, `internal/admin/`, `internal/textnorm/`, `internal/prosody/`, `Dockerfile`, `.golangci.yml` | Modular monolith HTTP API (`chi`+`huma`), background worker & shared `workerapp` runner, SQL migrations, `sqlc` queries, auth, users/media, poems/hashtags, social graph/comments/safety, feeds/explore/trending/writers/search, notifications & SSE, async Gemini AI pipeline, admin moderation & audit logs, pure Go text normalizer & prosody engine, seed CLI, and EXPLAIN/JWT benchmark CLI |
| Benchmarks | `benchmarks/` | `k6/for-you.js`, `k6/search.js`, `k6/queries.json`, `results.md`, `search-eval.md` | 100k-poem `k6` load scripts, multilingual query fixtures, SLA report, and search precision/recall eval report |
| Web SPA | `apps/web/` | `package.json`, `vite.config.ts`, `biome.json`, `playwright.config.ts`, `e2e/`, `src/main.tsx`, `src/App.tsx`, `src/app/`, `src/features/`, `src/shared/`, `Dockerfile` | React 19 + Vite + TypeScript + Tailwind CSS v4 frontend application and Playwright E2E suite |
| API Client | `packages/api-client/` | `package.json`, `src/schema.d.ts`, `src/index.ts` | Shared TypeScript OpenAPI client package (`@qafia/api-client`) |
