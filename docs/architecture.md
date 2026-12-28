# Architecture

GoPay is one Go program that serves a JSON API. PostgreSQL is the source of truth. Redis holds copies of balances for faster reads, and the app works without it.

- [High-level architecture](#high-level-architecture)
- [Request lifecycle](#request-lifecycle)
- [Authentication flow](#authentication-flow)
- [Money transfer flow](#money-transfer-flow)
- [Redis caching flow](#redis-caching-flow)
- [Deployment architecture](#deployment-architecture)
- [Design decisions](#design-decisions)
- [Known limitations](#known-limitations)

See also [the database](database.md) and [how GoPay uses Go](go.md).

## High-level architecture

This is what exists and runs today, locally and in CI:

```mermaid
flowchart TB
    client([Client]) -->|HTTP + JSON| router
    subgraph app [Go server in a Docker container]
        router["Gin router and global middleware<br/>logs, panic recovery, body limit, deadline"]
        router -->|protected routes| auth["Authentication middleware<br/>checks the access token"]
        router -->|public routes| handler
        auth --> handler["Handler layer<br/>HTTP in and out"]
        handler --> service["Service layer<br/>business rules"]
        service --> repo["Repository layer<br/>SQL"]
        service --> cache["Balance cache"]
    end
    repo -->|pgx connection pool| pg[(PostgreSQL)]
    cache -.->|optional| redis[(Redis)]
```

Each layer uses the next through an interface. `cmd/server/main.go` creates every layer and connects them, so tests can replace any one with a fake.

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

## Request lifecycle

1. `net/http` accepts the connection and runs the request in its own goroutine.
2. **Logger** starts a timer. At the end it writes one JSON line with the method, path, status, duration and client IP. It leaves out the query string, headers and body, which may be sensitive.
3. **Recovery** turns a panic into a 500 response, so one bad request cannot stop the server.
4. **BodyLimit** rejects bodies over 1 MiB, and **Timeout** sets a 10-second deadline that reaches every SQL query.
5. On protected routes, **RequireAuth** checks the token and stores the user's ID.
6. The **handler** decodes JSON and calls the service.
7. The **service** validates the input, applies the rules and uses the repositories.
8. The handler writes the result, or `writeError` turns the error into a status and code. The cause of an unexpected error goes only to the log.

When the process is asked to stop, it accepts no new connections and gives running requests up to `SHUTDOWN_TIMEOUT` to finish.

## Authentication flow

```mermaid
sequenceDiagram
    participant C as Client
    participant A as Auth service
    participant M as Token check
    participant P as PostgreSQL
    C->>A: Register with email, name and password
    A->>A: Validate, then hash the password with bcrypt
    A->>P: Save the user and an empty wallet in one transaction
    A-->>C: 201 with the user
    C->>A: Log in with email and password
    A->>P: Find the user
    A->>A: Compare the password with the hash
    A-->>C: 200 with an access token
    C->>M: Request with Authorization: Bearer token
    M->>M: Check signature, algorithm, issuer and expiry
    M-->>C: 401 if any check fails, otherwise the request continues
```

- Passwords are hashed with bcrypt at cost 12, which makes guessing them from a stolen database slow.
- Tokens are JWTs signed with HMAC-SHA256 and last 15 minutes. They contain only the user's ID, the issuer and two times.
- The validator accepts only that algorithm, so a token cannot choose a weaker one.
- An unknown email takes as long to reject as a wrong password, so login times do not reveal who has an account.
- The user's ID always comes from the token, never from the request. Nobody can ask for another user's wallet.

## Money transfer flow

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Transfer service
    participant P as PostgreSQL
    participant R as Redis
    C->>S: POST /api/v1/transfers with a token and an Idempotency-Key
    S->>S: Validate the key, amount, currency and receiver email
    S->>P: BEGIN
    S->>P: Insert the idempotency key
    alt Key already used by this user
        S->>P: Load the original transaction
        S->>P: COMMIT
        Note over S,P: No money moves. A different request with the same key gets 422
    else New key
        S->>P: Find both wallets
        S->>P: Lock both wallets in ID order (SELECT … FOR UPDATE)
        S->>S: Check the sender's balance
        S->>P: Insert the transaction
        S->>P: Debit the sender and add a ledger entry
        S->>P: Credit the receiver and add a ledger entry
        S->>P: COMMIT
        Note over S,P: Any error before this point rolls everything back
    end
    S->>R: Clear both cached balances
    S-->>C: 201 with the transfer
```

The code is `Transfer` and `move` in [transfer.go](../internal/service/transfer.go).

### What happens when something goes wrong

| Situation | Result |
| --- | --- |
| **Two transfers from one wallet at once** | The second waits for the first one's lock, then sees the new balance. Both succeed only if there is enough money for both |
| **The same request twice, even at the same moment** | The second insert of the key waits for the first to finish, then returns the original transfer |
| **Not enough money** | 422 `INSUFFICIENT_BALANCE`. Everything is rolled back, including the key, so the same key works after adding money |
| **A database operation fails halfway** | PostgreSQL undoes every step. There is never a debit without its credit |
| **The server crashes** | PostgreSQL rolls back the unfinished transaction when the connection drops |
| **Opposite transfers, A to B and B to A** | They cannot deadlock, because both lock the wallets in the same order. See [deadlocks](database.md#how-transactions-work) |
| **Waiting too long for a lock** | 503 `TIMEOUT` after 10 seconds |
| **The reply is lost after the commit** | The client cannot tell. It retries with the same key and gets the original result |

### What is guaranteed

A network cannot guarantee that a request arrives exactly once, and GoPay does not claim it. The guarantee comes from the database: for one user and one key, **at most one transfer is committed**, however often the request arrives.

This holds while the key exists. Keys are kept for at least 24 hours, and nothing deletes them automatically yet.

## Redis caching flow

Redis makes `GET /api/v1/wallet/balance` cheaper by answering repeated reads without a PostgreSQL query. This is the cache-aside pattern:

```mermaid
flowchart TB
    read([Read a balance]) --> ask{In Redis?}
    ask -->|hit| reply([Return it])
    ask -->|miss| db[Read PostgreSQL]
    ask -->|Redis fails| dbonly[Read PostgreSQL]
    dbonly --> reply2([Return it, cache nothing])
    db --> same{Version unchanged?}
    same -->|yes| store[Store it for 30 s] --> reply3([Return it])
    same -->|no| reply3
    transfer([Transfer commits]) --> clear[Delete both balances<br/>and raise both versions]
```

| Key | Value | Expires after |
| --- | --- | --- |
| `gopay:{<user id>}:balance` | Balance in paise | `BALANCE_CACHE_TTL`, 30 seconds by default |
| `gopay:{<user id>}:version` | A counter raised by every transfer | 1 hour |

- **Why a version?** A slow reader could load the old balance, lose the race with a transfer, and then store the old value. The changed version stops that. A small Lua script checks and stores in one step.
- **Only balances are cached.** No names, emails, tokens or passwords. `GET /api/v1/wallet` always reads PostgreSQL.
- **If Redis is down**, balances come from PostgreSQL and transfers continue. Each Redis call gives up after 250 ms, or 500 ms when clearing balances.
- **If Redis fails exactly when a transfer clears a balance**, the old one can be shown until it expires.

**Transfers never read the cache.** A cached balance can be out of date, and approving a payment from it could spend money that is already gone. Transfers use only the locked row in PostgreSQL.

## Deployment architecture

Prepared, **not deployed yet**. See the [Google Cloud guide](gcp-deployment.md) for the diagram, status and commands.

Locally, [Docker Compose](docker.md) runs the same image with PostgreSQL and Redis.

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

## Known limitations

- **No rate limiting.** Passwords can be guessed without limit, and each login uses noticeable CPU time. Add this before any public use.
- No deposits or withdrawals through the API. `docs/dev-deposit.sql` adds test money.
- No endpoint for transaction history.
- No logout, refresh tokens, password reset or email verification.
- Registration and transfers reveal whether an email address has an account.
- The app and the migrations use the same database user, which owns the tables. A separate user with fewer rights would protect the ledger better.
- No metrics or tracing, only structured logs.
