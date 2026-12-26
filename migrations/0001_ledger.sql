-- Ledger: append-only, double-entry, balanced per currency (spec 001).

CREATE TABLE ledger_txns (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id  uuid        NOT NULL,
    kind        text        NOT NULL CHECK (kind <> ''),
    source_ref  text        NOT NULL CHECK (source_ref <> ''),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, source_ref)
);
CREATE INDEX ledger_txns_payment_idx ON ledger_txns (payment_id);

CREATE TABLE ledger_entries (
    id            bigint   GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    txn_id        uuid     NOT NULL REFERENCES ledger_txns (id),
    account       text     NOT NULL CHECK (account <> ''),
    direction     char(1)  NOT NULL CHECK (direction IN ('D', 'C')),
    amount_minor  bigint   NOT NULL CHECK (amount_minor > 0),
    currency      char(3)  NOT NULL CHECK (currency ~ '^[A-Z]{3}$')
);
CREATE INDEX ledger_entries_txn_idx     ON ledger_entries (txn_id);
CREATE INDEX ledger_entries_account_idx ON ledger_entries (account, currency);

-- Balance check, run at COMMIT (deferred constraint triggers).
-- SQLSTATE LD001 = unbalanced, LD002 = too few entries, LD003 = mutation.
CREATE FUNCTION ledger_check_balanced() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    tid uuid;
    n   int;
    bad text;
BEGIN
    IF TG_TABLE_NAME = 'ledger_txns' THEN
        tid := NEW.id;
    ELSE
        tid := NEW.txn_id;
    END IF;

    SELECT count(*) INTO n FROM ledger_entries WHERE txn_id = tid;
    IF n < 2 THEN
        RAISE EXCEPTION 'ledger txn % has % entries, need at least 2', tid, n
            USING ERRCODE = 'LD002';
    END IF;

    SELECT currency INTO bad
      FROM ledger_entries
     WHERE txn_id = tid
     GROUP BY currency
    HAVING sum(CASE WHEN direction = 'D' THEN amount_minor::numeric
                    ELSE -amount_minor::numeric END) <> 0
     LIMIT 1;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'ledger txn % is unbalanced in %', tid, bad
            USING ERRCODE = 'LD001';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER ledger_txns_balanced
    AFTER INSERT ON ledger_txns
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION ledger_check_balanced();

CREATE CONSTRAINT TRIGGER ledger_entries_balanced
    AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION ledger_check_balanced();

-- Append-only, even for the table owner.
CREATE FUNCTION ledger_reject_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger is append-only (% on %)', TG_OP, TG_TABLE_NAME
        USING ERRCODE = 'LD003';
END;
$$;

CREATE TRIGGER ledger_txns_no_mutation
    BEFORE UPDATE OR DELETE ON ledger_txns
    FOR EACH ROW EXECUTE FUNCTION ledger_reject_mutation();
CREATE TRIGGER ledger_entries_no_mutation
    BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION ledger_reject_mutation();
CREATE TRIGGER ledger_txns_no_truncate
    BEFORE TRUNCATE ON ledger_txns
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_reject_mutation();
CREATE TRIGGER ledger_entries_no_truncate
    BEFORE TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION ledger_reject_mutation();

-- App role: INSERT and SELECT only. The service's login role is made a member
-- of payments_app at deploy time (no credentials live in the repo).
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'payments_app') THEN
        CREATE ROLE payments_app NOLOGIN;
    END IF;
END
$$;

REVOKE ALL ON ledger_txns, ledger_entries FROM PUBLIC;
GRANT SELECT, INSERT ON ledger_txns, ledger_entries TO payments_app;
GRANT USAGE ON SEQUENCE ledger_entries_id_seq TO payments_app;
