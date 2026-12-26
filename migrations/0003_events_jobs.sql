-- Webhooks, transactional outbox, jobs/DLQ, and consumed event deduplication (milestone 3).

CREATE TABLE webhook_events (
    gateway     text        NOT NULL,
    event_id    text        NOT NULL,
    payload     jsonb       NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (gateway, event_id)
);

CREATE TABLE outbox (
    id           bigserial   PRIMARY KEY,
    topic        text        NOT NULL,
    key          text        NOT NULL,
    payload      jsonb       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

CREATE TABLE jobs (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    type         text        NOT NULL,
    payload      jsonb       NOT NULL,
    attempts     int         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts int         NOT NULL DEFAULT 5 CHECK (max_attempts > 0),
    run_at       timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    status       text        NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending', 'processing', 'done', 'dead')),
    last_error   text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX jobs_ready_idx ON jobs (run_at, id) WHERE status IN ('pending', 'processing');
CREATE INDEX jobs_dead_idx ON jobs (updated_at DESC) WHERE status = 'dead';

CREATE TABLE consumed_events (
    consumer    text        NOT NULL,
    event_id    text        NOT NULL,
    consumed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

REVOKE ALL ON webhook_events, outbox, jobs, consumed_events FROM PUBLIC;
GRANT SELECT, INSERT ON webhook_events, consumed_events TO payments_app;
GRANT SELECT, INSERT, UPDATE ON outbox, jobs TO payments_app;
GRANT USAGE, SELECT ON SEQUENCE outbox_id_seq TO payments_app;
