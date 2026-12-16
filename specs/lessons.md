# Compound Lessons

> Append a 1-row entry ONLY when a non-trivial bug, framework quirk, or environment trap is solved. Read before planning or debugging.

| Date | Area | Gotcha / Root Cause | Prevention Rule |
| --- | --- | --- | --- |
| 2026-12-15 | pnpm v12 | `pnpm install` fails with `ERR_PNPM_IGNORED_BUILDS` when native build scripts (`@biomejs/biome`) are not approved; `onlyBuiltDependencies` is ignored in pnpm 12. | Declare `allowBuilds: { "<pkg>": true }` in `pnpm-workspace.yaml`. |
| 2026-12-15 | Docker / MinIO | Official `minio/minio` and `minio/mc` repositories were removed from Docker Hub (`pull access denied`). | Use `pgsty/minio:latest` and `pgsty/mc:latest` drop-in mirrors in `docker-compose.yml`. |
| 2026-12-15 | Windows Go Toolchain | `go test -race ./...` requires `CGO_ENABLED=1` + `gcc` (absent by default on Windows), and `govulncheck` lives in `$(go env GOPATH)/bin`. | Add `$(go env GOPATH)/bin` to `PATH` and install MinGW `gcc` (or run `-race` in Linux Docker/CI). |
| 2026-12-15 | Windows Git / Biome | Git `core.autocrlf=true` checks out CRLF line endings on Windows, causing Biome formatter (`lineEnding: lf`) to fail `biome check`. | Pin `* text=auto eol=lf` in root `.gitattributes` and normalize with `biome check --write`. |
| 2026-12-15 | Huma v2 Errors | Returning a `huma.StatusError` directly from a handler bypasses `huma.NewErrorWithContext`, leaving context fields like `requestId` unset. | Register a Huma `Transformer` to inject `requestId` from `RequestIDFromContext` on `*platform.ErrorResponse`. |
| 2026-12-15 | Docker / pnpm | Missing root `.dockerignore` caused `COPY apps/web ./apps/web` to overwrite Linux container `node_modules` symlinks with Windows host files, breaking Vite module resolution. | Keep `**/node_modules` (and build/env artifacts) in root `.dockerignore`. |
| 2026-12-15 | Docker Compose / Config | `api` service omitted `MAIL_PROVIDER`, `SMTP_ADDR`, `RESEND_API_KEY`, and `MAIL_FROM` in `docker-compose.yml`, causing crash-loop on `LoadConfig` validation. | Keep all required `LoadConfig` env vars with `.env.example`-matching defaults in every Go service in `docker-compose.yml`. |
| 2026-12-15 | Postgres / API Boot | Fresh `postgres` volumes started with an empty schema, causing `500` on `GET /api/v1/languages` until migrations were applied manually. | Run idempotent `apidb.MigrateUp(bootCtx, cfg.DatabaseURL)` during normal API server startup before serving HTTP traffic. |
| 2026-12-16 | Docker / MinIO | Newly created MinIO bucket defaulted to private (`403` XML on `GET`), causing Chrome `net::ERR_BLOCKED_BY_ORB` when rendering confirmed avatar URLs. | Run `mc anonymous set download "local/$$S3_BUCKET"` inside `minio-init` in `docker-compose.yml`. |
| 2026-12-16 | Go / Bengali Unicode | Precomposed Bengali Nukta characters (`ড়`, `ঢ়`, `য়`) decompose in Unicode NFC (`ড+\u09BC`, etc.) and break multi-rune Go char literals. | Use explicit `\u09DC`/`\u09DD`/`\u09DF` escapes in Go code and handle both precomposed and `<base>+\u09BC` forms. |
