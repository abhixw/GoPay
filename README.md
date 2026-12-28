# GoPay

[![CI](https://github.com/abhixw/GoPay/actions/workflows/ci.yml/badge.svg)](https://github.com/abhixw/GoPay/actions/workflows/ci.yml)

GoPay is the backend of a digital wallet, written in Go. Users register, get a wallet and send each other money through a REST API.

> **GoPay is a simulation.** It is not connected to any bank or payment network and does not process real money.

Moving money between two wallets sounds simple: subtract here, add there. The hard part is staying correct when the server crashes between the two steps, when two payments spend the same balance at once, or when a phone loses its connection and sends the payment again. GoPay is about solving those problems properly.

| | Status |
| --- | --- |
| API, PostgreSQL, Redis, Docker | Working and tested |
| CI with GitHub Actions | Runs on every push |
| Google Cloud | Guide and release workflow prepared, **not deployed** |

**Contents:** [Problems solved](#problems-solved) · [Objectives](#objectives) · [Architecture](#architecture) · [Technology](#technology) · [Run with Docker](#run-with-docker) · [Try it](#try-it) · [API](#api) · [Testing](#testing) · [Google Cloud](#google-cloud) · [Limitations](#limitations)

## Problems solved

| Problem | How GoPay handles it |
| --- | --- |
| Secure login | bcrypt password hashes, and signed access tokens that expire after 15 minutes |
| Wallets and balances | One INR wallet per user, created together with the account. Amounts are whole paise, never floating point |
| Safe transfers | Debit, credit, transaction and ledger entries are saved in one database transaction: all or nothing |
| Simultaneous transfers | Both wallets are locked before the balance is checked, always in the same order, so nobody can overspend or deadlock |
| Duplicate requests | Every payment has an idempotency key, saved together with the transfer. Retrying it returns the original result |
| Consistent data | PostgreSQL itself refuses negative balances, mismatched currencies and changes to the ledger |
| Fast balance reads | Redis caches balances. PostgreSQL stays the source of truth, and Redis can fail without affecting money |
| Scalable deployment | The server keeps no state between requests, so several copies can run at once. It ships as one small Docker image |
| Preventing mistakes | CI runs every test, a race detector and a vulnerability scan on each push |

## Objectives

Reached:

- Build a REST API in Go with Gin, in separate handler, service and repository layers
- Authenticate users with JWT access tokens
- Design a relational schema in PostgreSQL that enforces its own rules
- Transfer money atomically and prevent race conditions with row locks
- Prevent duplicate transfers with idempotency keys
- Cache balances in Redis
- Package everything with Docker
- Test and build every change with GitHub Actions

Prepared, but not done yet: running on Cloud Run with Cloud SQL.

## Architecture

```mermaid
flowchart TB
    client([Client]) -->|HTTP + JSON| router
    subgraph run ["Docker container (planned: Cloud Run)"]
        direction TB
        router["Gin router"] --> auth["Authentication middleware"] --> handler["Handler layer"] --> service["Service layer"] --> repo["Repository layer"]
    end
    repo --> pg[("PostgreSQL<br/>(planned: Cloud SQL)")]
    service -.->|balance cache| redis[(Redis)]

    actions["GitHub Actions"] -.-> ar["Artifact Registry"] -.-> run
    sm["Secret Manager"] -.-> run
    run -.-> log["Cloud Logging"]

    classDef planned stroke-dasharray: 5 5
    class ar,sm,log planned
```

Dashed boxes are Google Cloud services that are prepared but not running yet. The Redis arrow is dashed because Redis is optional.

| Document | Contents |
| --- | --- |
| [Architecture](docs/architecture.md) | Request, login, transfer and caching flows; design decisions |
| [Database](docs/database.md) | Every table, ER diagram, locking, isolation, migrations |
| [Go](docs/go.md) | Why Go, and where its concepts are used |
| [API reference](docs/api.md) | Endpoints, examples, error codes |
| [Docker](docs/docker.md) | Image, Compose services, commands |
| [Testing and CI/CD](docs/testing.md) | Results, how to run the tests, pipeline |
| [Google Cloud](docs/gcp-deployment.md) | Status, costs, deployment, releases, rollback |
| [Configuration](docs/configuration.md) | Every environment variable |
| [Troubleshooting](docs/troubleshooting.md) | Common problems and maintenance |

## Technology

| Technology | Why it was chosen |
| --- | --- |
| **Go, Gin** | Handles many requests at once, makes every error visible, and compiles to one program. [More](docs/go.md) |
| **PostgreSQL** (pgx, goose) | Transactions, row locks and constraints keep money consistent. [More](docs/database.md) |
| **Redis** | Answers repeated balance reads without a database query. [More](docs/architecture.md#redis-caching-flow) |
| **Docker** | The same image runs on a laptop, in CI and in the cloud. [More](docs/docker.md) |
| **GitHub Actions** | Finds mistakes before they are released. [More](docs/testing.md#cicd-pipeline) |
| **Google Cloud** (planned) | Cloud Run adds and removes instances as traffic changes; Cloud SQL manages PostgreSQL and its backups. [More](docs/gcp-deployment.md) |

## Run with Docker

Create `.env` once, then start everything:

```sh
cp .env.example .env
sed -i.bak -e "s/^JWT_SECRET=.*/JWT_SECRET=$(openssl rand -hex 32)/" \
  -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env && rm .env.bak

docker compose up --build
```

The API is then at `http://localhost:8080`. The migrations run automatically.

```sh
docker compose logs -f      # follow the logs
docker compose down         # stop; data is kept
docker compose down -v      # stop and DELETE all local data
```

## Try it

```sh
API=http://localhost:8080/api/v1
curl $API/auth/register -d '{"email":"asha@example.com","full_name":"Asha Rao","password":"correct horse battery"}'
curl $API/auth/register -d '{"email":"ravi@example.com","full_name":"Ravi Iyer","password":"correct horse battery"}'

# There is no deposit endpoint yet, so add ₹1000 of test money directly.
docker compose exec -T postgres psql -U gopay \
  -v email=asha@example.com -v amount=100000 < docs/dev-deposit.sql

TOKEN=$(curl -s $API/auth/login -d '{"email":"asha@example.com","password":"correct horse battery"}' |
  sed -E 's/.*"access_token":"([^"]+)".*/\1/')
curl $API/transfers -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: $(uuidgen)" \
  -d '{"receiver_email":"ravi@example.com","amount":25050,"currency":"INR"}'
curl $API/wallet/balance -H "Authorization: Bearer $TOKEN"
```

The last command shows ₹749.50: `{"amount":74950,"currency":"INR","formatted":"749.50"}`.

## API

| Method | Path | Token | Purpose |
| --- | --- | --- | --- |
| POST | `/api/v1/auth/register` | | Create a user and their wallet |
| POST | `/api/v1/auth/login` | | Get an access token |
| GET | `/api/v1/users/me` | Yes | Your profile |
| GET | `/api/v1/wallet` | Yes | Your wallet |
| GET | `/api/v1/wallet/balance` | Yes | Only your balance |
| POST | `/api/v1/transfers` | Yes | Send money; needs an `Idempotency-Key` header |
| GET | `/api/v1/status` | | Start time and uptime |
| GET | `/health`, `/ready` | | Process is running; database is reachable |

The [API reference](docs/api.md) has examples and all error codes.

## Testing

79 tests pass, 44 of them against a real PostgreSQL server, with 91.7% statement coverage and no races found. They include simultaneous transfers, duplicate requests, failures halfway and Redis outages. [Full results](docs/testing.md).

```sh
go test -race ./...    # integration tests also need TEST_DATABASE_URL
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

## Google Cloud

**Not deployed.** The [guide](docs/gcp-deployment.md) covers Cloud Run, Cloud SQL, Artifact Registry, Secret Manager and Cloud Logging, with least-privilege service accounts, for about $12 a month. A [release workflow](.github/workflows/deploy.yml) is ready but has never run.

## Limitations

The most important: there is **no rate limiting**, so passwords could be guessed without limit. There are also no deposits, withdrawals, transaction history or logout. See the [full list](docs/architecture.md#known-limitations).
