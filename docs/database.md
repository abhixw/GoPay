# Database

GoPay stores everything in PostgreSQL. This page describes the schema after all eight files in [`migrations`](../migrations) have run.

**Why PostgreSQL:** a transfer changes several rows that must succeed or fail together. PostgreSQL offers transactions, row locks and constraints that the application cannot bypass by mistake.

## Entity relationship diagram

```mermaid
erDiagram
    users ||--o{ wallets : owns
    users ||--o{ idempotency_keys : sends
    wallets |o--o{ transactions : "pays from"
    wallets |o--o{ transactions : "receives into"
    transactions ||--o{ ledger_entries : "is recorded by"
    wallets ||--o{ ledger_entries : "is changed by"
    transactions ||--o| idempotency_keys : "is created by"

    users {
        uuid id PK
        text email "unique, ignoring case"
        text full_name
        text password_hash "bcrypt"
        timestamptz created_at
        timestamptz updated_at
    }
    wallets {
        uuid id PK
        uuid user_id FK "unique with currency"
        text currency
        bigint balance "paise, never below 0"
        timestamptz created_at
        timestamptz updated_at
    }
    transactions {
        uuid id PK
        text type "deposit, withdrawal, transfer"
        text status "pending, completed, failed"
        uuid from_wallet_id FK "null for deposits"
        uuid to_wallet_id FK "null for withdrawals"
        bigint amount "paise, above 0"
        text currency "must match both wallets"
        timestamptz created_at
        timestamptz updated_at
    }
    ledger_entries {
        bigint id PK
        uuid transaction_id FK "unique with wallet_id"
        uuid wallet_id FK
        bigint amount "negative is a debit"
        bigint balance_after "never below 0"
        timestamptz created_at
    }
    idempotency_keys {
        uuid user_id PK, FK
        text key PK
        text request_hash "SHA-256"
        uuid transaction_id FK "unique, checked at commit"
        timestamptz created_at
        timestamptz expires_at
    }
```

| Relationship | Type |
| --- | --- |
| User to wallets | One to many: one per currency. The app creates only an INR wallet, so today it is one to one in practice |
| Wallet to transactions | One to many, twice: as sender and as receiver |
| Transaction to ledger entries | One to many. A transfer has exactly two |
| Transaction to idempotency key | One to zero or one |

## Tables

Every column is `NOT NULL` unless marked "nullable". Every `created_at` and `updated_at` is `timestamptz` and defaults to `now()`.

### users

People who can log in.

| Column | Type | Rules |
| --- | --- | --- |
| `id` | `uuid` | Primary key, random |
| `email` | `text` | Not empty |
| `full_name` | `text` | Not empty |
| `password_hash` | `text` | Not empty. A bcrypt hash, never the password |
| `created_at`, `updated_at` | `timestamptz` | |

Index: `users_email_unique`, unique on `lower(email)`. It stops duplicates that differ only in case, even when two people register at the same moment, and serves login lookups.

### wallets

One user's balance in one currency.

| Column | Type | Rules |
| --- | --- | --- |
| `id` | `uuid` | Primary key, random |
| `user_id` | `uuid` | Foreign key to `users`. A user with a wallet cannot be deleted |
| `currency` | `text` | Three capital letters |
| `balance` | `bigint` | Minor units. Defaults to 0 and **cannot be below 0** |
| `created_at`, `updated_at` | `timestamptz` | |

Unique constraints: `(user_id, currency)` allows one wallet per currency and serves lookups by user. `(id, currency)` exists so that `transactions` can refer to both columns.

### transactions

One movement of money.

| Column | Type | Rules |
| --- | --- | --- |
| `id` | `uuid` | Primary key, random or supplied by an idempotency key |
| `type` | `text` | `deposit`, `withdrawal` or `transfer` |
| `status` | `text` | `pending` (default), `completed` or `failed` |
| `from_wallet_id` | `uuid`, nullable | With `currency`, foreign key to `wallets (id, currency)` |
| `to_wallet_id` | `uuid`, nullable | With `currency`, foreign key to `wallets (id, currency)` |
| `amount` | `bigint` | Above 0 |
| `currency` | `text` | Three capital letters. The foreign keys force it to match both wallets |
| `created_at`, `updated_at` | `timestamptz` | |

`transactions_wallets_match_type` requires the right wallets for each type, and stops a wallet from paying itself. Indexes on `(from_wallet_id, created_at DESC)` and `(to_wallet_id, created_at DESC)` support the foreign keys and a future history endpoint.

The API creates only completed INR transfers. The other types and statuses are allowed by the schema but not used by the app. `docs/dev-deposit.sql` adds a `deposit` for testing.

### ledger_entries

Every balance change, one row per wallet. A transfer has two rows that add up to zero, and a wallet's balance equals the sum of its entries.

| Column | Type | Rules |
| --- | --- | --- |
| `id` | `bigint` | Primary key, always generated |
| `transaction_id` | `uuid` | Foreign key to `transactions` |
| `wallet_id` | `uuid` | Foreign key to `wallets` |
| `amount` | `bigint` | Not 0. Negative is a debit, positive a credit |
| `balance_after` | `bigint` | The new balance, not below 0 |
| `created_at` | `timestamptz` | |

`(transaction_id, wallet_id)` is unique, so a transaction cannot change a wallet twice. An index on `(wallet_id, id DESC)` serves a wallet's history. A trigger rejects `UPDATE`, `DELETE` and `TRUNCATE`: mistakes are corrected with a new, opposite entry.

### idempotency_keys

Remembers which transaction a request produced.

| Column | Type | Rules |
| --- | --- | --- |
| `user_id` | `uuid` | Primary key with `key`. Foreign key to `users` |
| `key` | `text` | Not empty. Chosen by the client |
| `request_hash` | `text` | SHA-256 of the receiver, amount and currency. Detects a key reused for a different request |
| `transaction_id` | `uuid` | Random and unique. Foreign key to `transactions` |
| `created_at` | `timestamptz` | |
| `expires_at` | `timestamptz` | 24 hours after creation. Indexed, to find old keys |

The key is inserted before its transaction, so that foreign key is checked at commit (`DEFERRABLE INITIALLY DEFERRED`). A key can therefore never be saved without its transaction.

goose keeps its own table, `goose_db_version`, to remember which migrations have run.

## Money

Amounts are `bigint` in the database and `int64` in Go, counted in paise: ₹250.50 is `25050`. Floating point cannot store most decimal fractions exactly (`0.1 + 0.2` is not `0.3`), and small errors would add up. The highest possible balance is about ₹92 quadrillion, and `move` checks that a credit cannot exceed it.

## How transactions work

`Transactor.WithinTx` in [transactor.go](../internal/repository/postgres/transactor.go) gives the service a set of repositories that share one database transaction. If the function returns `nil`, it commits. If it returns an error, everything is rolled back.

**Isolation level:** PostgreSQL's default, Read Committed, combined with explicit row locks. A stricter level such as Serializable would also be safe, but would sometimes cancel transactions that the app must then retry.

**Row locks:** `WalletRepository.LockByIDs` reads both wallets with:

```sql
SELECT … FROM wallets WHERE id = ANY($1) ORDER BY id FOR UPDATE
```

A second transfer that needs either wallet waits here until the first one commits or rolls back. It then sees the new balance, so its check is correct.

**Deadlocks:** `ORDER BY id` makes every transfer lock wallets in the same order. Two opposite transfers therefore cannot each hold a wallet the other needs. If PostgreSQL ever did find a deadlock, it would cancel one transaction. The app does not retry it: the client gets a 500, nothing is saved, and the same idempotency key can be sent again.

**Negative balances** are prevented twice: the service checks the locked balance, and `CHECK (balance >= 0)` rejects the change even if that check had a bug.

## Connection pooling

Opening a PostgreSQL connection is slow and each one uses server memory. `database.Connect` creates a `pgxpool` pool, and requests borrow a connection and return it. By default the pool holds 2 to 10 connections, replaces each after an hour and closes extra idle ones after 30 minutes. See [configuration](configuration.md#database-connections).

If all connections are busy, a request waits, at most until its 10-second deadline.

## Migrations

Migrations are numbered SQL files, each with an `Up` and a `Down` part, run by [goose](https://github.com/pressly/goose) and compiled into the `migrate` program.

```sh
go run ./cmd/migrate up       # apply everything pending
go run ./cmd/migrate down     # revert only the latest
go run ./cmd/migrate status
```

| File | Change |
| --- | --- |
| `00001_create_users` | Users |
| `00002_create_wallets` | Wallets |
| `00003_create_transactions` | Transactions |
| `00004_create_idempotency_keys` | Idempotency keys |
| `00005_add_users_password_hash` | Password hashes |
| `00006_wallet_per_user` | An INR wallet for every existing user; currencies must match |
| `00007_create_ledger_entries` | The append-only ledger |
| `00008_link_idempotency_keys_to_transactions` | Keys point to their transaction instead of storing a response |

A lock in the database stops two migrations from running at once. The server does not migrate on startup. Once a migration has been shared, add a new one and leave the old one unchanged.
