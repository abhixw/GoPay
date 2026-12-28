-- +goose Up
CREATE TABLE wallets (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID        NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    currency   TEXT        NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    -- Minor units (paise, cents). Never use floating point for money.
    balance    BIGINT      NOT NULL DEFAULT 0 CHECK (balance >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- One wallet per currency. Its index also serves lookups by user_id.
    CONSTRAINT wallets_user_currency_unique UNIQUE (user_id, currency)
);

-- +goose Down
DROP TABLE wallets;
