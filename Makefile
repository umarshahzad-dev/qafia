.PHONY: up gen check e2e promote-admin

up:
	docker compose up -d --build

gen:
	cd apps/api && sqlc generate
	cd apps/api && go run ./cmd/api --export-openapi openapi.yaml
	pnpm --filter @qafia/api-client generate

check:
	cd apps/api && golangci-lint run
	cd apps/api && govulncheck ./...
	cd apps/api && go test -race ./...
	pnpm --filter web biome check
	pnpm --filter web typecheck
	pnpm --filter web test
	pnpm audit --audit-level=high

e2e:
	@echo "[make e2e] Stub: Playwright E2E suite will be implemented in M2."

promote-admin:
	@test -n "$(EMAIL)" || (echo "Usage: make promote-admin EMAIL=user@example.com" && exit 1)
	cd apps/api && go run ./cmd/api --promote-admin "$(EMAIL)"
