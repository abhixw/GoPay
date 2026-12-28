# Testing

Unit tests need nothing but Go:

```sh
go test ./...
```

Integration tests also need a real PostgreSQL server, and one needs Redis. **They are skipped if these variables are not set**, so a passing run without them proves much less:

```sh
createdb gopay_test
export TEST_DATABASE_URL='postgres://localhost:5432/gopay_test?sslmode=disable'
export TEST_REDIS_URL=redis://localhost:6379/0
go test -race ./...
```

Each database test creates its own schema and drops it afterwards. The Redis test deletes its own keys.

## What is tested

| Where | What |
| --- | --- |
| Beside the code in `internal` and `cmd` | Configuration, tokens, business rules, HTTP responses, cache behavior, startup and shutdown |
| `tests` | Migrations up and down, SQL and constraints, and the complete API against PostgreSQL: concurrent transfers, retries, rollbacks, timeouts and Redis failures |
| `scripts/smoke.sh URL` | A running server from the outside: health, registration, login and balance |

To repeat the concurrency tests, which can expose rare timing bugs:

```sh
go test -race -count=10 -run 'Transfer|Idempot|Concurrent' ./tests
```

## Coverage

```sh
go test -coverpkg=./cmd/...,./internal/... -coverprofile=cover.out ./...
go tool cover -html=cover.out
```

## Continuous integration

`.github/workflows/ci.yml` runs on every pull request and every push to `main`:

| Job | Checks |
| --- | --- |
| Check, test and build | Dependencies, `gofmt`, `go vet`, all tests with PostgreSQL 18 and Redis 8, the race detector, build. Fails if any test is skipped |
| Known vulnerabilities | `govulncheck` |
| Docker image and Compose stack | Builds the image, starts the whole stack and runs the smoke test |

Deployment is a separate workflow that only runs when started by hand. See [Automate releases](DEPLOY_GCP.md#automate-releases).
