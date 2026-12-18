.PHONY: up gen check e2e promote-admin bench backup-drill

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
	pnpm --filter web test:e2e

promote-admin:
	@test -n "$(EMAIL)" || (echo "Usage: make promote-admin EMAIL=user@example.com" && exit 1)
	cd apps/api && go run ./cmd/api --promote-admin "$(EMAIL)"

BENCH_DB_URL ?= postgres://qafia:qafia@localhost:5432/qafia?sslmode=disable
BENCH_JWT_SECRET ?= $(or $(JWT_ACCESS_SECRET),dev-only-change-me-32-byte-secret-key)
BENCH_API_URL ?= http://host.docker.internal:8080/api/v1

bench:
	cd apps/api && go run ./cmd/bench explain --db "$(BENCH_DB_URL)"
	cd apps/api && JWT_ACCESS_SECRET="$(BENCH_JWT_SECRET)" go run ./cmd/bench tokens --db "$(BENCH_DB_URL)" --out ../../benchmarks/k6/.tokens.json
	MSYS_NO_PATHCONV=1 docker run --rm --add-host=host.docker.internal:host-gateway -e API_BASE_URL="$(BENCH_API_URL)" -v "$(CURDIR)/benchmarks/k6:/scripts" -w /scripts grafana/k6 run --summary-trend-stats="avg,min,med,p(90),p(95),p(99),max" /scripts/for-you.js
	MSYS_NO_PATHCONV=1 docker run --rm --add-host=host.docker.internal:host-gateway -e API_BASE_URL="$(BENCH_API_URL)" -v "$(CURDIR)/benchmarks/k6:/scripts" -w /scripts grafana/k6 run --summary-trend-stats="avg,min,med,p(90),p(95),p(99),max" /scripts/search.js

backup-drill:
	sh scripts/backup-restore-drill.sh
