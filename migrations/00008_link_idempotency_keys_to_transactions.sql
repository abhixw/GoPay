-- +goose Up
-- A key now points at the transaction it produced, in place of a copy of the
-- response. The key is inserted first, so its foreign key is checked at commit:
-- PostgreSQL refuses to commit a key whose transaction does not exist.
ALTER TABLE idempotency_keys
    DROP CONSTRAINT idempotency_keys_response_complete,
    DROP COLUMN response_status,
    DROP COLUMN response_body,
    ADD COLUMN transaction_id UUID NOT NULL DEFAULT gen_random_uuid(),
    ADD CONSTRAINT idempotency_keys_transaction_unique UNIQUE (transaction_id),
    ADD CONSTRAINT idempotency_keys_transaction_fkey
        FOREIGN KEY (transaction_id) REFERENCES transactions (id) ON DELETE RESTRICT
        DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE idempotency_keys
    DROP COLUMN transaction_id,
    ADD COLUMN response_status INTEGER,
    ADD COLUMN response_body JSONB,
    ADD CONSTRAINT idempotency_keys_response_complete CHECK (
        (response_status IS NULL) = (response_body IS NULL)
    );
