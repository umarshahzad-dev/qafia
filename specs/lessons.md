# Compound Lessons

> Append a 1-row entry ONLY when a non-trivial bug, framework quirk, or environment trap is solved. Read before planning or debugging.

| Date | Area | Gotcha / Root Cause | Prevention Rule |
| --- | --- | --- | --- |
| 2026-12-15 | pnpm v12 | `pnpm install` fails with `ERR_PNPM_IGNORED_BUILDS` when native build scripts (`@biomejs/biome`) are not approved; `onlyBuiltDependencies` is ignored in pnpm 12. | Declare `allowBuilds: { "<pkg>": true }` in `pnpm-workspace.yaml`. |
| 2026-12-15 | Docker / MinIO | Official `minio/minio` and `minio/mc` repositories were removed from Docker Hub (`pull access denied`). | Use `pgsty/minio:latest` and `pgsty/mc:latest` drop-in mirrors in `docker-compose.yml`. |
| 2026-12-15 | Windows Go Toolchain | `go test -race ./...` requires `CGO_ENABLED=1` + `gcc` (absent by default on Windows), and `govulncheck` lives in `$(go env GOPATH)/bin`. | Add `$(go env GOPATH)/bin` to `PATH` and install MinGW `gcc` (or run `-race` in Linux Docker/CI). |
| 2026-12-15 | Windows Git / Biome | Git `core.autocrlf=true` checks out CRLF line endings on Windows, causing Biome formatter (`lineEnding: lf`) to fail `biome check`. | Pin `* text=auto eol=lf` in root `.gitattributes` and normalize with `biome check --write`. |
| 2026-12-15 | Huma v2 Errors | Returning a `huma.StatusError` directly from a handler bypasses `huma.NewErrorWithContext`, leaving context fields like `requestId` unset. | Register a Huma `Transformer` to inject `requestId` from `RequestIDFromContext` on `*platform.ErrorResponse`. |