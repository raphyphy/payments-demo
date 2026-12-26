# Walkthrough 02b: React + Vite checkout UI

## What was built

- `web/` (ADR 0003): React 19 + TypeScript + Vite single-page app. All npm dependencies live under `web/`; the Go module is untouched.
- `web/vite.config.ts`: proxies `/api` to `http://127.0.0.1:8080` in dev so no CORS configuration is needed yet.
- `web/src/api.ts`: typed client for saved cards, payments, capture and refunds. Generates a fresh `Idempotency-Key` per mutating action.
- `web/src/App.tsx`: customer selector, save-card form (clears PAN and CVC immediately after tokenisation), saved-card list with radio select and delete, checkout form, and payment status panel with capture and partial refund actions. Shows clear error codes for `card_duplicate` (with `existing_card_id`), `card_expired`, and `card_declined` (with `reason`).
- `web/src/App.test.tsx`: Vitest + React Testing Library tests verifying the card number is never written to `localStorage`/`sessionStorage`, is cleared from the input after saving, and that `card_duplicate` conflicts render cleanly.

## How a request flows

1. User enters a card number, expiry and CVC and clicks **Save card**.
2. `api.saveCard` sends `POST /api/customers/{id}/cards` with a generated `Idempotency-Key`. Vite proxies this to `cmd/api`.
3. On 201, the UI immediately clears `pan` and `cvc` from React state, selects the new card, and refreshes the list.
4. Clicking **Pay** sends `POST /api/payments` with the selected `card_id` (no raw card data). From the status panel the user can click **Capture** or submit a partial **Refund**.

## Key trade-offs

- **Dev proxy instead of CORS:** keeps `cmd/api` simpler in milestone 2, though production builds will need either a reverse proxy or explicit CORS headers.
- **Per-click `Idempotency-Key`:** simple, but a double-click before state updates still generates one key per call unless the button is disabled (we disable buttons while `busy`).

## Weak spots

- No Playwright browser e2e tests yet (planned once the API + worker are wired together).
- No retry button yet that reuses the same `Idempotency-Key` after a `202 outcome_unknown`.
- No admin view yet for the ledger or event trail.

## Three improvements to try

1. Store the pending `Idempotency-Key` in component state when `POST /payments` returns `202 outcome_unknown` and show a **Retry payment** button that reuses that exact key.
2. Add a Playwright test running against `cmd/api` + Testcontainers/compose covering save card -> duplicate -> pay -> capture -> partial refund.
3. Add a simple card-number input formatter (spaces every 4 digits) and inline Luhn validation before submit.
