# M0-1 — Repo Scaffold, Docker Compose, Makefile & CI

- **Branch:** `feat/m0-1-repo-scaffold`
- **Go Module:** `github.com/umarshahzad-dev/qafia/apps/api`
- **Local Prerequisites (before `/spec-build`):** `go` 1.23+, `pnpm` (via Corepack or standalone), `make`, `golangci-lint`, `govulncheck`, `docker` + `docker compose`.

---

## 1. Requirements & Non-Goals

| ID | Requirement | Measurable Pass / Fail Criteria |
| --- | --- | --- |
| R1 | **Root Workspace & Env Contract** | `.gitignore`, `package.json`, `pnpm-workspace.yaml` (`apps/web`, `packages/*`), and `.env.example` exist at repo root. `.env.example` declares all 22 variables from `specs/architecture.md` §5 plus `VITE_GOOGLE_CLIENT_ID`, with safe local defaults and zero real secrets. |
| R2 | **Go API & Worker Scaffold (`apps/api`)** | `go.mod` uses Go `1.23+`, module `github.com/umarshahzad-dev/qafia/apps/api`, and direct deps `github.com/go-chi/chi/v5` + `github.com/danielgtaylor/huma/v2`. `cmd/api/main.go` boots a `chi`+`huma` HTTP server on `API_PORT` (default `8080`) with graceful shutdown; `cmd/worker/main.go` boots a minimal stub process with graceful shutdown; `cmd/seed/main.go` compiles and exits `0`. `.golangci.yml` is configured. `cmd/api/main_test.go` has >= 1 passing test. `golangci-lint run`, `govulncheck ./...`, and `go test -race ./...` all exit `0`. |
| R3 | **Web SPA & API Client Scaffold** | `apps/web` initializes React 19, Vite, TypeScript (`strict: true`, `noUncheckedIndexedAccess: true`), Tailwind CSS v4 (`@tailwindcss/vite`), Biome, and Vitest with minimal `src/App.tsx` + `src/App.test.tsx`. `packages/api-client` (`@qafia/api-client`) configures `openapi-typescript` as devDependency and exports a typed placeholder module (`src/index.ts`) until `M0-3`. `pnpm --filter web biome check`, `pnpm --filter web typecheck`, `pnpm --filter web test`, and `pnpm audit --audit-level=high` all exit `0`. |
| R4 | **Docker Compose Local Stack** | `docker-compose.yml` defines 7 core services (`postgres:16-alpine`, `redis:7-alpine`, `minio/minio`, `axllent/mailpit`, `api`, `worker`, `web`) plus one-shot `minio-init` (`minio/mc`) to create bucket `qafia-media`. Infra services define `healthcheck` blocks; `postgres` and `minio` use named volumes; `apps/api/Dockerfile` (multi-stage with `api` and `worker` targets) and `apps/web/Dockerfile` build cleanly. `docker compose config` exits `0` and `docker compose up -d --build` brings all services up without crash loops. |
| R5 | **Makefile & GitHub Actions CI** | `Makefile` defines `up`, `gen`, `check`, `e2e`, and `promote-admin`. `make check` runs all Go and Web checks in one command; `make up` runs `docker compose up -d --build`; `make gen`, `make e2e`, and `make promote-admin` wire target invocations cleanly (with explicit stub notice where `M0-2`/`M0-3`/`M2` artifacts do not yet exist). `.github/workflows/ci.yml` runs on push and PR to `master`/`main` with Go (`golangci-lint`, `govulncheck ./...`, `go test -race ./...`) and Web (`biome check`, `typecheck`, `test`, `pnpm audit --audit-level=high`) jobs. |

### Non-Goals
- No PostgreSQL schema, `golang-migrate` files, `sqlc.yaml`, or `testcontainers-go` tests (`M0-2`).
- No `internal/platform` packages, custom Huma error envelope, `/healthz`/`/readyz`/`/metrics`, `GET /api/v1/languages`, `--export-openapi`, `--promote-admin` DB logic, or `/terms` & `/privacy` pages (`M0-3`).
- No Playwright E2E test suite (`M2`) and zero features from `docs/DEFERRED.md`.

---

## 2. Ordered Implementation Plan

Execute in order; keep every file minimal and strictly within M0-1 scope.

1. **Root repo config & env contract**
   - Create `.gitignore` (ignore `.env`, `node_modules/`, `dist/`, `coverage/`, Go binaries, `.DS_Store`, OS/IDE junk).
   - Create `.env.example` with all 22 variables from `specs/architecture.md` §5 + `VITE_GOOGLE_CLIENT_ID`.
   - Create `pnpm-workspace.yaml` (`packages: ["apps/web", "packages/*"]`) and root `package.json` (private monorepo root, `packageManager` pinned to pnpm).

2. **Go backend scaffold (`apps/api/`)**
   - Create `apps/api/go.mod` (`module github.com/umarshahzad-dev/qafia/apps/api`, `go 1.23`, `chi/v5`, `huma/v2`).
   - Create `apps/api/.golangci.yml` (standard Go linters: `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `misspell`, `revive`).
   - Create `apps/api/cmd/api/main.go` (reads `API_PORT` default `8080`, wires `chi.NewRouter()` + `humachi.New`, handles `SIGINT`/`SIGTERM` graceful shutdown).
   - Create `apps/api/cmd/api/main_test.go` (smoke test verifying router initializes cleanly).
   - Create `apps/api/cmd/worker/main.go` (minimal stub logging startup and awaiting `SIGINT`/`SIGTERM`).
   - Create `apps/api/cmd/seed/main.go` (minimal stub logging "seed implemented in M2" and exiting `0`).
   - Create `apps/api/Dockerfile` (multi-stage: `builder` compiling `./cmd/api` and `./cmd/worker`, plus minimal `api` and `worker` runtime targets).

3. **Shared API client package (`packages/api-client/`)**
   - Create `packages/api-client/package.json` (`name: "@qafia/api-client"`, `type: "module"`, `openapi-typescript` devDependency, `generate` script targeting `../../apps/api/openapi.yaml` -> `src/schema.d.ts`).
   - Create `packages/api-client/tsconfig.json` (`strict: true`, `noEmit: true`).
   - Create `packages/api-client/src/index.ts` (minimal placeholder export until `M0-3` OpenAPI generation).

4. **Web SPA scaffold (`apps/web/`)**
   - Create `apps/web/package.json` (`name: "web"`, React 19, Vite, TypeScript, Tailwind CSS v4 + `@tailwindcss/vite`, `@biomejs/biome`, `vitest`, `@testing-library/react`, `jsdom`, `@qafia/api-client: workspace:*`; scripts: `dev`, `build`, `preview`, `typecheck`, `test`, `biome`).
   - Create `apps/web/tsconfig.json` (`strict: true`, `noUncheckedIndexedAccess: true`, `jsx: "react-jsx"`).
   - Create `apps/web/vite.config.ts` (React + Tailwind v4 plugins, Vitest `jsdom` config).
   - Create `apps/web/biome.json` (lint + format rules enabled, ignoring `dist/`).
   - Create `apps/web/index.html`, `apps/web/src/index.css` (`@import "tailwindcss";`), `apps/web/src/main.tsx`, `apps/web/src/App.tsx` (minimal Qafia placeholder shell), and `apps/web/src/App.test.tsx` (renders `App` and asserts heading).
   - Create `apps/web/Dockerfile` (Node dev/preview container exposing `5173`).

5. **Docker Compose, Makefile & CI**
   - Create `docker-compose.yml` (`postgres`, `redis`, `minio`, `minio-init`, `mailpit`, `api`, `worker`, `web` with healthchecks, env defaults from `.env.example`, and named volumes `postgres_data`, `minio_data`).
   - Create `Makefile` with targets `up`, `gen`, `check`, `e2e`, `promote-admin`.
   - Create `.github/workflows/ci.yml` with `api` and `web` jobs matching `make check`.

6. **Documentation update**
   - Update `specs/codebase-map.md` (keep under 80 lines) to register `apps/api/`, `apps/web/`, `packages/api-client/`, and root infra files (`docker-compose.yml`, `Makefile`, `.github/workflows/ci.yml`).

---

## 3. Verification Checklist

### Automated Checks (must all exit `0` during `/spec-build`)
- [ ] `pnpm install` (generates workspace lockfile cleanly)
- [ ] `cd apps/api && go mod tidy`
- [ ] `make check` — specifically confirming real output for:
  - `golangci-lint run` (in `apps/api`)
  - `govulncheck ./...` (in `apps/api`)
  - `go test -race ./...` (in `apps/api`)
  - `pnpm --filter web biome check`
  - `pnpm --filter web typecheck`
  - `pnpm --filter web test`
  - `pnpm audit --audit-level=high`
- [ ] `pnpm --filter web build` (production Vite bundle succeeds)
- [ ] `docker compose config` (valid Compose YAML)
- [ ] `docker compose up -d --build` followed by `docker compose ps` confirming `postgres`, `redis`, `minio`, `mailpit`, `api`, `worker`, `web` are running/healthy and `minio-init` exited `0`, then `docker compose down`.

### Minimal Manual / Smoke Checks
- [ ] Verify `.env.example` contains zero real credentials and matches every variable in `specs/architecture.md` §5.
- [ ] Verify `apps/web` renders cleanly on `http://localhost:5173` when stack is up (reconnaissance-first: start stack, wait for Vite ready, inspect rendered root heading before asserting).
- [ ] Confirm `specs/codebase-map.md` is updated and stays `< 80` lines.
