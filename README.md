# GoPay

A cloud-native payment backend written in Go with the Gin framework.

**Status:** HTTP server with health and status endpoints. Authentication and payments are not implemented yet.

## Run

Requires the Go version listed in `go.mod`, or newer.

```sh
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

Settings come from environment variables. All have defaults.

| Variable | Default | Description |
| --- | --- | --- |
| `APP_NAME` | `gopay` | Name reported by the health endpoint |
| `APP_ENV` | `development` | `development` or `production` |
| `PORT` | `8080` | HTTP port |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed for in-flight requests on shutdown |

The app does not read `.env` itself. To use one, load it into your shell:

```sh
cp .env.example .env
set -a; source .env; set +a
go run ./cmd/server
```

## Test and build

```sh
go vet ./...
go test -race ./...
go build -o bin/server ./cmd/server
```

## Structure

| Path | Purpose |
| --- | --- |
| `cmd/server` | Entry point: loads config, wires dependencies, starts the server |
| `internal/config` | Environment-based settings |
| `internal/routes` | Maps URLs to handlers |
| `internal/middleware` | Request logging and panic recovery |
| `internal/handler` | HTTP requests and responses |
| `internal/response` | The JSON envelope used by every endpoint |
| `internal/service` | Business logic |
| `internal/repository` | Data access (placeholder) |
| `internal/models` | Domain types (placeholder) |
| `internal/database` | Database connection (placeholder) |
| `internal/cache` | Cache connection (placeholder) |
| `migrations` | SQL schema changes |
| `tests` | Integration tests; unit tests sit beside the code they test |
| `docs` | Project documentation |
