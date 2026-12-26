-- Payments, refunds, saved cards, idempotency keys (milestone 2).

CREATE TABLE cards (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    merchant_id    text        NOT NULL,
    customer_id    text        NOT NULL,
    gateway        text        NOT NULL,
    gateway_token  text        NOT NULL,   -- vault token; the PAN is never stored
    brand          text        NOT NULL,
    last4          char(4)     NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    exp_month      smallint    NOT NULL CHECK (exp_month BETWEEN 1 AND 12),
    exp_year       smallint    NOT NULL CHECK (exp_year BETWEEN 2000 AND 2099),
    fingerprint    text        NOT NULL,   -- HMAC-SHA256(key, PAN)
    created_at     timestamptz NOT NULL DEFAULT now(),
    deleted_at     timestamptz
);
-- One live copy of a card per customer. Deleted cards can be saved again.
CREATE UNIQUE INDEX cards_one_live_per_customer
    ON cards (merchant_id, customer_id, fingerprint) WHERE deleted_at IS NULL;
CREATE INDEX cards_customer_idx ON cards (merchant_id, customer_id) WHERE deleted_at IS NULL;

-- Risk signal: the same card seen on several customers.
CREATE TABLE card_sightings (
    merchant_id  text        NOT NULL,
    fingerprint  text        NOT NULL,
    customer_id  text        NOT NULL,
    first_seen   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, fingerprint, customer_id)
);

CREATE TABLE payments (
    id              uuid        PRIMARY KEY,
    merchant_id     text        NOT NULL,
    customer_id     text        NOT NULL,
    card_id         uuid        NOT NULL REFERENCES cards (id),
    amount_minor    bigint      NOT NULL CHECK (amount_minor > 0),
    currency        char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    status          text        NOT NULL CHECK (status IN
                        ('CREATED','AUTHORIZED','CAPTURED','SETTLED','FAILED','VOIDED')),
    failure_reason  text,
    version         int         NOT NULL DEFAULT 1,
    gateway_ref     text,
    captured_minor  bigint      NOT NULL DEFAULT 0,
    refunded_minor  bigint      NOT NULL DEFAULT 0,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT captured_within_amount CHECK (captured_minor BETWEEN 0 AND amount_minor),
    -- Total refunds never exceed the captured amount, even under concurrency.
    CONSTRAINT refunds_within_captured CHECK (refunded_minor BETWEEN 0 AND captured_minor)
);
CREATE INDEX payments_merchant_idx ON payments (merchant_id, created_at DESC);

CREATE TABLE refunds (
    id              uuid        PRIMARY KEY,
    payment_id      uuid        NOT NULL REFERENCES payments (id),
    amount_minor    bigint      NOT NULL CHECK (amount_minor > 0),
    status          text        NOT NULL CHECK (status IN ('PENDING','SUCCEEDED','FAILED')),
    gateway_ref     text,
    failure_reason  text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX refunds_payment_idx ON refunds (payment_id);

ALTER TABLE ledger_txns
    ADD CONSTRAINT ledger_txns_payment_fk FOREIGN KEY (payment_id) REFERENCES payments (id);

CREATE TABLE idempotency_keys (
    merchant_id    text        NOT NULL,
    key            text        NOT NULL CHECK (length(key) BETWEEN 1 AND 255),
    request_hash   text        NOT NULL,
    status         text        NOT NULL CHECK (status IN ('in_flight','done')),
    response_code  int,
    response       jsonb,
    locked_at      timestamptz NOT NULL DEFAULT now(),
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, key)
);

REVOKE ALL ON cards, card_sightings, payments, refunds, idempotency_keys FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON cards, card_sightings, payments, refunds TO payments_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON idempotency_keys TO payments_app;
