-- +goose Up
-- Every balance change, one row per wallet affected. A transfer has two rows
-- that add up to zero. A wallet's balance equals the sum of its entries.
CREATE TABLE ledger_entries (
    id             BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transaction_id UUID        NOT NULL REFERENCES transactions (id) ON DELETE RESTRICT,
    wallet_id      UUID        NOT NULL REFERENCES wallets (id) ON DELETE RESTRICT,
    -- Minor units: negative for a debit, positive for a credit.
    amount         BIGINT      NOT NULL CHECK (amount <> 0),
    balance_after  BIGINT      NOT NULL CHECK (balance_after >= 0),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

    CONSTRAINT ledger_entries_transaction_wallet_unique UNIQUE (transaction_id, wallet_id)
);

CREATE INDEX ledger_entries_wallet_idx ON ledger_entries (wallet_id, id DESC);

-- History is never edited. Fix a mistake by recording a new, opposite entry.
-- +goose StatementBegin
CREATE FUNCTION reject_ledger_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger_entries is append-only';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ledger_entries_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION reject_ledger_change();

-- +goose Down
DROP TABLE ledger_entries;
DROP FUNCTION reject_ledger_change();
