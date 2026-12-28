-- +goose Up
-- Registration now creates an INR wallet. Give one to users who predate that.
INSERT INTO wallets (user_id, currency)
SELECT id, 'INR' FROM users
ON CONFLICT (user_id, currency) DO NOTHING;

-- A transaction must use the same currency as its wallets. A foreign key can
-- only point at unique columns, hence the extra constraint on wallets.
ALTER TABLE wallets ADD CONSTRAINT wallets_id_currency_unique UNIQUE (id, currency);

ALTER TABLE transactions
    DROP CONSTRAINT transactions_from_wallet_id_fkey,
    DROP CONSTRAINT transactions_to_wallet_id_fkey,
    ADD CONSTRAINT transactions_from_wallet_currency_fkey
        FOREIGN KEY (from_wallet_id, currency) REFERENCES wallets (id, currency) ON DELETE RESTRICT,
    ADD CONSTRAINT transactions_to_wallet_currency_fkey
        FOREIGN KEY (to_wallet_id, currency) REFERENCES wallets (id, currency) ON DELETE RESTRICT;

-- +goose Down
-- Wallets created above are kept: they may hold money by now.
ALTER TABLE transactions
    DROP CONSTRAINT transactions_from_wallet_currency_fkey,
    DROP CONSTRAINT transactions_to_wallet_currency_fkey,
    ADD CONSTRAINT transactions_from_wallet_id_fkey
        FOREIGN KEY (from_wallet_id) REFERENCES wallets (id) ON DELETE RESTRICT,
    ADD CONSTRAINT transactions_to_wallet_id_fkey
        FOREIGN KEY (to_wallet_id) REFERENCES wallets (id) ON DELETE RESTRICT;

ALTER TABLE wallets DROP CONSTRAINT wallets_id_currency_unique;
