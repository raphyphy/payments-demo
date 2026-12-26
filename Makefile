.PHONY: run up down api web web-install web-test web-build fmt vet test check

# Start infra, API, and UI together in one terminal
run: up
	@test -f .env || cp .env.example .env
	@test -d web/node_modules || (cd web && npm install)
	@set -a && . ./.env && set +a && \
		trap 'kill 0' INT TERM EXIT; \
		go run ./cmd/api & \
		(cd web && npm run dev) & \
		wait

# Start Postgres, Redpanda, and Jaeger
up:
	docker compose up -d --wait

# Stop local infra
down:
	docker compose down

# Run the payments API (requires DATABASE_URL, CARD_FINGERPRINT_KEY, API_KEYS)
api:
	go run ./cmd/api

# Run the React + Vite checkout UI (proxies /api -> localhost:8080)
web:
	cd web && npm run dev

web-install:
	cd web && npm install

web-test:
	cd web && npm test

web-build:
	cd web && npm run build

# Format Go code
fmt:
	gofmt -l -w cmd internal migrations

# Static analysis
vet:
	go vet ./...

# Run Go tests with the race detector
test:
	go test -race ./...

# Full check (matches CI)
check: vet test web-test web-build
	@test -z "$$(gofmt -l cmd internal migrations)" || (echo "gofmt needed"; exit 1)
