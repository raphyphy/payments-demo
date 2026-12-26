# Walkthrough 00: scaffold, local infra, CI

## What was built

- `go.mod`: module `payments-demo`, no third-party dependencies yet.
- `internal/archtest`: a test that parses imports under `internal/payments` and `internal/ledger` and fails if any LLM/AI SDK or agent/MCP/LLM package shows up. This enforces the "no AI in the core" invariant.
- `docker-compose.yml`: Postgres 17, Redpanda (Kafka API) and Jaeger (OTLP), all bound to 127.0.0.1, with healthchecks. The credentials in it are throwaway defaults for local dev; `.env.example` shows how to override them.
- `.github/workflows/ci.yml`: gofmt check, `go vet`, the import invariant test, `go test -race`, and a basic secret scan.
- `Makefile`, `.gitignore` (ignores `.env` and `.cache/`).

## How a check flows

CI runs `go test ./internal/archtest/...`. `TestCoreHasNoAIImports` calls `ForbiddenImports` on `../payments` and `../ledger` (skipped while they don't exist). `ForbiddenImports` walks every `.go` file, parses imports only, and reports any that match a forbidden prefix. Any hit fails the build.

## Trade-offs

- A denylist of prefixes catches known SDKs, but a new AI SDK won't be caught until it's added to the list. An allowlist for the core (standard library, pgx, and our own packages) would be stricter.
- Compose pins image versions for repeatability, so they go stale unless someone bumps them.
- Redpanda runs in dev-container mode: fine locally, not a production config.

## Weak spots

- `docker-compose.yml` has **not been run**: Docker's engine wasn't reachable from my sandbox. Please run `docker compose up -d --wait` once and tell me if anything fails.
- CI has never run on GitHub (this folder isn't a git repo yet).
- The secret scan is a couple of regexes, not a real scanner.

## Three improvements to try

1. Switch the import check to an allowlist and add a test that fails when a new top-level package appears without being classified.
2. Add `govulncheck` and `staticcheck` to CI.
3. Add a compose profile that also starts the three Go binaries, so a single command gives a running system.
