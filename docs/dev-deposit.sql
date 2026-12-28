-- Adds test money to a wallet, because GoPay has no deposit endpoint yet.
-- For local development only. The amount is in paise.
--
--   psql "$DATABASE_URL" -v email=a@example.com -v amount=100000 -f docs/dev-deposit.sql
WITH wallet AS (
    UPDATE wallets SET balance = balance + :amount, updated_at = now()
    FROM users
    WHERE users.id = wallets.user_id AND lower(users.email) = lower(:'email') AND wallets.currency = 'INR'
    RETURNING wallets.id, wallets.balance
), deposit AS (
    INSERT INTO transactions (type, status, to_wallet_id, amount, currency)
    SELECT 'deposit', 'completed', id, :amount, 'INR' FROM wallet
    RETURNING id
)
INSERT INTO ledger_entries (transaction_id, wallet_id, amount, balance_after)
SELECT deposit.id, wallet.id, :amount, wallet.balance FROM deposit, wallet
RETURNING balance_after;
