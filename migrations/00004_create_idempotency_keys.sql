-- +goose Up
CREATE TABLE idempotency_keys (
    user_id         UUID        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key             TEXT        NOT NULL CHECK (key <> ''),
    -- Detects the same key being reused for a different request.
    request_hash    TEXT        NOT NULL,
    -- Both are NULL while the first request is still being processed.
    response_status INTEGER,
    response_body   JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at      TIMESTAMPTZ NOT NULL,

    -- Keys only need to be unique per user.
    PRIMARY KEY (user_id, key),
    CONSTRAINT idempotency_keys_response_complete CHECK (
        (response_status IS NULL) = (response_body IS NULL)
    )
);

-- Finds expired keys to delete.
CREATE INDEX idempotency_keys_expires_at_idx ON idempotency_keys (expires_at);

-- +goose Down
DROP TABLE idempotency_keys;
