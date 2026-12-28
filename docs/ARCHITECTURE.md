# Architecture

## Overview

GoPay is one Go program that serves a JSON API. PostgreSQL is the source of truth. Redis holds copies of balances for faster reads, and the app works without it.

```mermaid
flowchart LR
    client([Client]) -->|HTTP + JSON| mw
    subgraph server [Go server]
        mw["Middleware<br/>logging, panic recovery,<br/>1 MiB body limit, 10 s deadline"]
        mw --> auth["Token check<br/>(protected routes)"]
        auth --> h["Handlers<br/>HTTP in and out"]
        mw -->|public routes| h
        h --> s["Services<br/>business rules"]
        s --> r["Repositories<br/>SQL"]
        s --> c["Balance cache"]
    end
    r -->|pgx pool| pg[(PostgreSQL)]
    c -.->|optional| redis[(Redis)]
```

Each layer knows only the one below it, through an interface. `cmd/server/main.go` creates every layer and connects them, so tests can replace any one with a fake.

| Package | Responsibility |
| --- | --- |
| `cmd/server` | Entry point: configuration, wiring, startup and graceful shutdown |
| `cmd/migrate` | Applies and reverts migrations |
| `internal/config` | Reads and validates environment variables |
| `internal/routes` | Maps URLs to handlers and sets the middleware order |
| `internal/middleware` | Request logs, panic recovery, body limit, deadline and token check |
| `internal/handler` | Decodes requests and turns results and errors into HTTP responses |
| `internal/response` | The JSON envelope every endpoint uses |
| `internal/service` | Business rules: registration, login, transfers, idempotency |
| `internal/auth` | Creates and validates access tokens |
| `internal/repository` | Data access interfaces and errors; `postgres` below it implements them |
| `internal/cache` | Redis balance cache |
| `internal/database` | Connection pool and migration runner |
| `internal/models` | Domain types and money formatting |
| `migrations` | SQL schema changes, compiled into the program |
| `tests` | Integration tests |

## Database schema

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

The schema allows deposits, withdrawals and other currencies. The API offers only INR transfers so far.

The database enforces the important rules itself, whatever the application does:

- A balance cannot go below zero.
- A transaction and its wallets must use the same currency.
- `ledger_entries` rejects updates, deletes and truncation.
- An idempotency key cannot be saved without the transaction it belongs to.

## How a transfer works

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Transfer service
    participant P as PostgreSQL
    participant R as Redis
    C->>S: POST /transfers with an Idempotency-Key
    S->>P: BEGIN
    S->>P: Insert the key
    alt Key already used by this user
        S->>P: Load the original transaction
        S->>P: COMMIT
    else New key
        S->>P: Lock both wallets in ID order (SELECT … FOR UPDATE)
        S->>S: Check the sender's balance
        S->>P: Insert the transaction
        S->>P: Debit the sender and add a ledger entry
        S->>P: Credit the receiver and add a ledger entry
        S->>P: COMMIT
    end
    S->>R: Clear both cached balances
    S-->>C: 201 with the transfer
```

If any step before the commit fails, PostgreSQL undoes all of them, including the key.

## Design decisions

| Decision | Reason | Cost |
| --- | --- | --- |
| Money is an integer number of paise | Floating point cannot represent most decimal amounts exactly | Clients must convert for display, so responses include `formatted` |
| Lock wallets with `FOR UPDATE` | Two transfers can never both spend the same balance | Transfers that share a wallet run one after another |
| Always lock in ID order | Opposite transfers (A to B and B to A) cannot deadlock | None worth noting |
| Keep a balance as well as a ledger | Reading a balance does not sum the whole history | Both must change in one database transaction |
| Save the idempotency key with the transfer | The key and the money are saved together or not at all | A replayed request still uses a database transaction |
| Transfers never read the cache | Redis can be wrong or down without affecting money | None |
| Short-lived signed tokens (15 minutes) | No database lookup is needed to check one | A token cannot be revoked before it expires |
| Migrations run separately from the server | Several instances can start without competing, and a bad migration stops the release | One more deployment step |

### What idempotency guarantees

A network cannot guarantee that a request is delivered exactly once. GoPay guarantees something else: for one user and one key, at most one transfer is committed, however often the request arrives. A client that gets no answer retries with the same key, and either performs the transfer or gets the original result.

This holds while the key exists. Keys are kept for at least 24 hours, and nothing deletes them automatically yet.

### Cached balances

`GET /wallet/balance` reads Redis, then PostgreSQL on a miss, and stores the result for 30 seconds. After a transfer, both balances are deleted and a version number goes up. A slow reader that loaded the old balance then finds a different version and does not store it.

If Redis fails exactly when a transfer needs to clear a balance, the old one can be shown until it expires. Transfers are not affected.

## Known limitations

- **No rate limiting.** Passwords can be guessed without limit, and each login uses noticeable CPU time. Add this before any public use.
- No deposits or withdrawals through the API. `docs/dev-deposit.sql` adds test money.
- No endpoint for transaction history.
- No logout, refresh tokens, password reset or email verification.
- Registration and transfers reveal whether an email address has an account.
- The app and the migrations use the same database user, which owns the tables. A separate user with fewer rights would protect the ledger better.
- No metrics or tracing, only structured logs.
