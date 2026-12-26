# ADR 0001: Saved cards via gateway tokenisation

Status: Accepted (2026-12-26)

## Context

Checkout must let a customer save a card and reuse it. The invariants say we never store or log raw card numbers. We also need to detect when someone saves the same card twice.

## Decision

- The card number (PAN) and CVC go straight to the gateway vault: the local simulator first, Stripe test mode later. We keep only the returned `gateway_token`.
- We store `brand`, `last4`, `exp_month`, `exp_year` and `fingerprint = HMAC-SHA256(key, PAN)`. The key comes from the environment and never sits in the repo.
- `unique(customer_id, fingerprint) where deleted_at is null`. Saving a duplicate returns 409 `card_duplicate` with the existing card ID.
- The same fingerprint on a different customer is allowed but recorded as a risk signal, which feeds `check_velocity_signals` later.
- Expiry is checked when the card is saved (422 `card_expired`) and again when it's charged. Gateway declines map to a `failure_reason` and the payment moves CREATED -> FAILED.
- Requests that carry a PAN are excluded from request logging. The idempotency `response` never contains PAN or CVC. `request_hash` is computed over a canonical body with the PAN replaced by its fingerprint.

## Trade-offs

- A keyed HMAC instead of a plain hash: the PAN space is small enough to brute-force a plain SHA-256. If the key leaks, fingerprints become linkable, so rotating the key means re-fingerprinting through the gateway.
- Our API still receives the PAN in transit, so it's still in PCI scope. In production, client-side tokenisation (Stripe Elements) would keep the PAN off our servers entirely.
- Soft delete keeps payment history linked to the card, and the partial unique index lets a customer save the card again after deleting it.
