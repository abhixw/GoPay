# GoPay

A cloud-native payment backend written in Go with the Gin framework.

**Status:** registration, login, wallets and transfers between users. Deposits and withdrawals are not implemented yet.

## Run with Docker

Create `.env` once, then start everything:

```sh
cp .env.example .env
sed -i.bak -e "s/^JWT_SECRET=.*/JWT_SECRET=$(openssl rand -hex 32)/" \
  -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env && rm .env.bak

docker compose up --build
curl http://localhost:8080/ready
```

Compose starts PostgreSQL and Redis, runs the migrations, then starts the app. PostgreSQL and Redis are reachable only from other containers. It uses its own settings for `DATABASE_URL` and `REDIS_URL`, not the ones in `.env`.

```sh
docker compose exec postgres psql -U gopay                # open a database shell
docker compose exec -T postgres psql -U gopay \
  -v email=a@example.com -v amount=100000 < docs/dev-deposit.sql   # add test money
docker compose logs -f app
docker compose down                                       # stop; data is kept
docker compose down -v                                    # stop and DELETE all data
```

PostgreSQL reads `POSTGRES_PASSWORD` only when it first creates its data. Changing it later needs `ALTER USER`, or `down -v` to start again.

## Deploy to Google Cloud

See [docs/DEPLOY_GCP.md](docs/DEPLOY_GCP.md) for costs, setup, releases and rollback.

## Run without Docker

Requires PostgreSQL 13 or newer and the Go version listed in `go.mod`, or newer.

```sh
createdb gopay
cp .env.example .env              # set JWT_SECRET; edit DATABASE_URL if needed
set -a; source .env; set +a       # the app does not read .env itself
go run ./cmd/migrate up
go run ./cmd/server
curl http://localhost:8080/health
```

## API

| Method | Path | Description |
| --- | --- | --- |
| GET | `/health` | Confirms the process is running |
| GET | `/ready` | Confirms the database is reachable too; 503 if not |
| GET | `/api/v1/status` | Service name, environment, start time and uptime |
| POST | `/api/v1/auth/register` | Creates a user from `email`, `full_name` and `password` |
| POST | `/api/v1/auth/login` | Returns an access token for `email` and `password` |
| GET | `/api/v1/users/me` | The caller's profile |
| GET | `/api/v1/wallet` | The caller's wallet, created at registration |
| GET | `/api/v1/wallet/balance` | Only the balance |
| POST | `/api/v1/transfers` | Sends `amount` paise to `receiver_email`; `currency` must be `INR` |

`/users/me`, `/wallet` and `/transfers` endpoints need an `Authorization: Bearer <token>` header.

Money is always an integer in minor units (paise). `formatted` is for display only:

```json
{"amount":125050,"currency":"INR","formatted":"1250.50"}
```

Passwords must be at least 12 characters and at most 72 bytes.

Every response uses the same envelope:

```json
{"success":true,"data":{"status":"ok","service":"gopay","environment":"development"}}
{"success":false,"error":{"code":"NOT_FOUND","message":"resource not found"}}
```

Error codes: `INVALID_REQUEST` and `VALIDATION_ERROR` and `SAME_WALLET` (400), `UNAUTHORIZED`, `TOKEN_EXPIRED` and `INVALID_CREDENTIALS` (401), `NOT_FOUND`, `WALLET_NOT_FOUND` and `RECEIVER_NOT_FOUND` (404), `METHOD_NOT_ALLOWED` (405), `EMAIL_TAKEN` (409), `REQUEST_TOO_LARGE` (413), `INSUFFICIENT_BALANCE` and `IDEMPOTENCY_KEY_REUSED` (422), `INTERNAL_ERROR` (500), `TIMEOUT` and `NOT_READY` (503).

### Transfers

The debit, credit, transaction and ledger entries are saved in one database transaction. Both wallets are locked in ID order first, so simultaneous transfers cannot overspend or deadlock. `ledger_entries` is append-only, and a wallet's balance always equals the sum of its entries.

Every transfer needs an `Idempotency-Key` header, such as a new UUID. Create one key per payment, and send the same key when retrying it:

| Situation | Result |
| --- | --- |
| Same key, same request | The original response, with `Idempotency-Replayed: true`. No money moves |
| Same key, different request | 422 `IDEMPOTENCY_KEY_REUSED` |
| The earlier attempt failed | Nothing was saved, so the transfer is attempted again |
| Timeout or lost connection | The outcome is unknown: retry with the same key |

Keys belong to one user and are remembered for at least 24 hours. Nothing deletes expired keys yet.

To add test money locally:

```sh
psql "$DATABASE_URL" -v email=a@example.com -v amount=100000 -f docs/dev-deposit.sql
```

### Balance cache

`GET /api/v1/wallet/balance` reads from Redis first and falls back to PostgreSQL. A transfer clears both users' cached balances before it responds. Transfers themselves never read the cache, so a wrong or missing entry cannot affect money.

Redis is optional. If it fails, balances come from PostgreSQL and transfers continue. If it fails exactly when a transfer needs to clear an entry, an old balance can be shown until `BALANCE_CACHE_TTL` passes.

Redis holds only user IDs, balances and version counters. Keep it on a private network.

## Configuration

Settings come from environment variables. `DATABASE_URL` and `JWT_SECRET` are required.

| Variable | Default | Description |
| --- | --- | --- |
| `APP_NAME` | `gopay` | Name reported by the health endpoint |
| `APP_ENV` | `development` | `development` or `production` |
| `PORT` | `8080` | HTTP port |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed for in-flight requests on shutdown |
| `DATABASE_URL` | none | PostgreSQL connection URL |
| `JWT_SECRET` | none | Signs access tokens; at least 32 bytes. Generate with `openssl rand -hex 32` |
| `JWT_ACCESS_TTL` | `15m` | Access token lifetime |
| `REDIS_URL` | none | Redis connection URL. Caching is off if empty |
| `BALANCE_CACHE_TTL` | `30s` | How long a balance stays cached |
| `DB_MAX_CONNS` | `10` | Most connections one instance opens |
| `DB_MIN_CONNS` | `2` | Connections kept open when idle |
| `DB_MAX_CONN_LIFETIME` | `1h` | Age at which a connection is replaced |
| `DB_MAX_CONN_IDLE_TIME` | `30m` | Idle time before an extra connection closes |
| `DB_CONNECT_TIMEOUT` | `5s` | Time allowed to reach the database at startup |

Across all instances, total connections must stay below PostgreSQL's `max_connections`.

## Migrations

```sh
go run ./cmd/migrate up       # apply pending migrations
go run ./cmd/migrate down     # revert the latest one
go run ./cmd/migrate status
```

Migrations are numbered SQL files in `migrations`, run by [goose](https://github.com/pressly/goose). Once a migration has been shared, add a new one and leave the old one unchanged. The server does not migrate on startup.

## Test and build

```sh
go vet ./...
go test -race ./...
go build -o bin/server ./cmd/server
```

Integration tests are skipped unless you point them at PostgreSQL and Redis. Each database test creates its own schema and drops it afterwards; the Redis test removes its own keys.

```sh
TEST_DATABASE_URL="$DATABASE_URL" TEST_REDIS_URL="$REDIS_URL" go test -race ./...
```

## Structure

| Path | Purpose |
| --- | --- |
| `cmd/server` | Entry point: loads config, wires dependencies, starts the server |
| `cmd/migrate` | Applies and reverts migrations |
| `internal/config` | Environment-based settings |
| `internal/auth` | Creates and validates access tokens |
| `internal/routes` | Maps URLs to handlers |
| `internal/middleware` | Request logging, panic recovery, body size limit and authentication |
| `internal/handler` | HTTP requests and responses |
| `internal/response` | The JSON envelope used by every endpoint |
| `internal/service` | Business logic |
| `internal/repository` | Data access interfaces and errors |
| `internal/repository/postgres` | Their PostgreSQL implementation |
| `internal/models` | Domain types |
| `internal/database` | Connection pool and migration runner |
| `internal/cache` | Redis balance cache |
| `migrations` | SQL schema changes |
| `tests` | Integration tests; unit tests sit beside the code they test |
| `docs` | Project documentation |
