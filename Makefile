.PHONY: up down fmt vet test check
up:
	docker compose up -d --wait
down:
	docker compose down
fmt:
	gofmt -l -w .
vet:
	go vet ./...
test:
	go test -race ./...
check: vet test
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed"; exit 1)
