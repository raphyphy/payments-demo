# ADR 0003: React + Vite checkout UI

Status: Accepted (2026-12-26)

## Decision

- The UI is a React + TypeScript + Vite app in `web/`. It talks to `cmd/api` over HTTP and is built to static files.
- It lands in milestone 2, alongside the payment API and saved cards.
- Tests: Vitest for components, Playwright for browser e2e. Go e2e tests use Testcontainers.
- This adds a Node toolchain and npm dependencies, which is a deliberate exception to "standard library first". All UI dependencies are confined to `web/`, and the Go module stays free of them.

## Trade-offs

- React is heavier than plain HTML served with go:embed (the alternative I recommended), but it's closer to what a real checkout needs and gives you something to practise on.
- Two toolchains in CI (Go and Node), so CI gets slower.
- The card form is the only place a PAN is typed. The UI must not log it, store it in browser storage, or send it to analytics. A test asserts this.
- In production we'd collect cards in gateway-hosted fields so the PAN never reaches our servers (ADR 0001).
