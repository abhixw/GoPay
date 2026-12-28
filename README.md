# GoPay

A cloud-native payment backend written in Go with the Gin framework.

**Status:** HTTP server and PostgreSQL storage layer. Authentication and payments are not implemented yet.

## Run

Requires PostgreSQL 13 or newer and the Go version listed in `go.mod`, or newer.

```sh
createdb gopay
cp .env.example .env              # edit DATABASE_URL if needed
set -a; source .env; set +a       # the app does not read .env itself
go run ./cmd/migrate up
go run ./cmd/server
curl http://localhost:8080/health
```

## API

| Method | Path | Description |
| --- | --- | --- |
| GET | `/health` | Confirms the process is running |
| GET | `/api/v1/status` | Service name, environment, start time and uptime |

Every response uses the same envelope:

```json
{"success":true,"data":{"status":"ok","service":"gopay","environment":"development"}}
{"success":false,"error":{"code":"NOT_FOUND","message":"resource not found"}}
```

Error codes: `NOT_FOUND` (404), `METHOD_NOT_ALLOWED` (405), `INTERNAL_ERROR` (500).

## Configuration

Settings come from environment variables. Only `DATABASE_URL` is required.

| Variable | Default | Description |
| --- | --- | --- |
| `APP_NAME` | `gopay` | Name reported by the health endpoint |
| `APP_ENV` | `development` | `development` or `production` |
| `PORT` | `8080` | HTTP port |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed for in-flight requests on shutdown |
| `DATABASE_URL` | none | PostgreSQL connection URL |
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

Integration tests are skipped unless you point them at a database. Each test creates its own schema and drops it afterwards.

```sh
TEST_DATABASE_URL="$DATABASE_URL" go test -race ./tests
```

## Structure

| Path | Purpose |
| --- | --- |
| `cmd/server` | Entry point: loads config, wires dependencies, starts the server |
| `cmd/migrate` | Applies and reverts migrations |
| `internal/config` | Environment-based settings |
| `internal/routes` | Maps URLs to handlers |
| `internal/middleware` | Request logging and panic recovery |
| `internal/handler` | HTTP requests and responses |
| `internal/response` | The JSON envelope used by every endpoint |
| `internal/service` | Business logic |
| `internal/repository` | Data access interfaces and errors |
| `internal/repository/postgres` | Their PostgreSQL implementation |
| `internal/models` | Domain types |
| `internal/database` | Connection pool and migration runner |
| `internal/cache` | Cache connection (placeholder) |
| `migrations` | SQL schema changes |
| `tests` | Integration tests; unit tests sit beside the code they test |
| `docs` | Project documentation |
