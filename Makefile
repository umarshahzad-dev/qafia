.PHONY: up gen check e2e promote-admin

up:
	docker compose up -d --build

gen:
	cd apps/api && sqlc generate
	@echo "[make gen] Reminder: --export-openapi -> @qafia/api-client will be added in M0-3."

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
	@echo "[make promote-admin] Stub: cmd/api --promote-admin $(EMAIL) will be implemented in M0-3."
