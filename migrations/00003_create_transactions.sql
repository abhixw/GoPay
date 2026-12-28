-- +goose Up
CREATE TABLE transactions (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    type           TEXT        NOT NULL CHECK (type IN ('deposit', 'withdrawal', 'transfer')),
    status         TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'completed', 'failed')),
    from_wallet_id UUID        REFERENCES wallets (id) ON DELETE RESTRICT,
    to_wallet_id   UUID        REFERENCES wallets (id) ON DELETE RESTRICT,
    amount         BIGINT      NOT NULL CHECK (amount > 0),
    currency       TEXT        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- Each type must have exactly the wallets that make sense for it.
    CONSTRAINT transactions_wallets_match_type CHECK (
        (type = 'deposit'    AND from_wallet_id IS NULL     AND to_wallet_id IS NOT NULL) OR
        (type = 'withdrawal' AND from_wallet_id IS NOT NULL AND to_wallet_id IS NULL) OR
        (type = 'transfer'   AND from_wallet_id IS NOT NULL AND to_wallet_id IS NOT NULL
                             AND from_wallet_id <> to_wallet_id)
    )
);

-- Wallet history, newest first. PostgreSQL does not index foreign keys itself.
CREATE INDEX transactions_from_wallet_idx ON transactions (from_wallet_id, created_at DESC);
CREATE INDEX transactions_to_wallet_idx ON transactions (to_wallet_id, created_at DESC);

-- +goose Down
DROP TABLE transactions;
