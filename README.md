# GoPay

[![CI](https://github.com/abhixw/GoPay/actions/workflows/ci.yml/badge.svg)](https://github.com/abhixw/GoPay/actions/workflows/ci.yml)

A payment backend in Go. Users register, get a wallet and send each other money, safely even when requests are repeated, run at the same time or fail halfway.

**Status:** a learning project, not ready for real money. It is not deployed anywhere, and it has [known limitations](docs/ARCHITECTURE.md#known-limitations), including no rate limiting.

## Features

- Registration and login with bcrypt passwords and short-lived JWT access tokens
- One INR wallet per user, with amounts stored as integers (paise)
- Transfers that complete fully or not at all, recorded in an append-only double-entry ledger
- Row locks that prevent overspending and deadlocks when transfers run at the same time
- Idempotency keys, so retrying a payment never charges twice
- An optional Redis balance cache that can fail without affecting money
- Health checks, structured logs, request deadlines and graceful shutdown

**Built with** Go, Gin, PostgreSQL (pgx, goose), Redis, Docker and GitHub Actions.

```mermaid
flowchart LR
    client([Client]) --> h[Middleware and handlers] --> s[Services] --> r[Repositories] --> pg[(PostgreSQL)]
    s -.->|balance cache| redis[(Redis)]
```

## Documentation

| Document | Contents |
| --- | --- |
| [Architecture](docs/ARCHITECTURE.md) | Diagrams, database schema, design decisions, limitations |
| [API reference](docs/API.md) | Endpoints, examples, error codes |
| [Configuration](docs/CONFIGURATION.md) | Every environment variable |
| [Testing](docs/TESTING.md) | Running the tests, and what CI checks |
| [Google Cloud](docs/DEPLOY_GCP.md) | Deployment guide, costs, releases, rollback |
| [Troubleshooting](docs/TROUBLESHOOTING.md) | Common problems and maintenance |

## Run with Docker

Create `.env` once, then start everything:

```sh
cp .env.example .env
sed -i.bak -e "s/^JWT_SECRET=.*/JWT_SECRET=$(openssl rand -hex 32)/" \
  -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env && rm .env.bak

docker compose up --build
```

Compose starts PostgreSQL and Redis, runs the migrations, then starts the app on port 8080. PostgreSQL and Redis are reachable only from other containers.

```sh
docker compose logs -f app
docker compose exec postgres psql -U gopay   # database shell
docker compose down                          # stop; data is kept
docker compose down -v                       # stop and DELETE all data
```

## Try it

```sh
API=http://localhost:8080/api/v1
curl $API/auth/register -d '{"email":"asha@example.com","full_name":"Asha Rao","password":"correct horse battery"}'
curl $API/auth/register -d '{"email":"ravi@example.com","full_name":"Ravi Iyer","password":"correct horse battery"}'

# There is no deposit endpoint yet, so add 1000.00 INR of test money directly.
docker compose exec -T postgres psql -U gopay \
  -v email=asha@example.com -v amount=100000 < docs/dev-deposit.sql

TOKEN=$(curl -s $API/auth/login -d '{"email":"asha@example.com","password":"correct horse battery"}' |
  sed -E 's/.*"access_token":"([^"]+)".*/\1/')
curl $API/transfers -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuidgen)" \
  -d '{"receiver_email":"ravi@example.com","amount":25050,"currency":"INR"}'
curl $API/wallet/balance -H "Authorization: Bearer $TOKEN"
```

## Run without Docker

Requires PostgreSQL 13 or newer and the Go version in `go.mod`, or newer. Redis is optional.

```sh
createdb gopay
cp .env.example .env              # set JWT_SECRET; edit DATABASE_URL if needed
set -a; source .env; set +a       # the app does not read .env itself
go run ./cmd/migrate up
go run ./cmd/server
```

To add test money, run `psql "$DATABASE_URL" -v email=asha@example.com -v amount=100000 -f docs/dev-deposit.sql`.

## Develop

```sh
gofmt -l .
go vet ./...
go test -race ./...               # integration tests need more: see docs/TESTING.md
go build -o bin/ ./cmd/...

go run ./cmd/migrate status       # or: up, down (reverts only the latest)
```

Migrations are numbered SQL files in `migrations`. Once one has been shared, add a new one and leave the old one unchanged. The server does not migrate on startup.

The [package overview](docs/ARCHITECTURE.md#overview) explains where things are.
