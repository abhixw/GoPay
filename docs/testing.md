# Testing and CI/CD

## Results

Measured on 29 December 2026 on macOS, with PostgreSQL and Redis available:

| Check | Result |
| --- | --- |
| `go test ./...` | **79 tests passed**, 0 failed, 0 skipped. 35 are unit tests and 44 need PostgreSQL |
| Statement coverage | **91.7%** with all tests, 56.4% with unit tests only |
| `go test -race ./...` | Passed, no data races found |
| `go vet`, `gofmt`, `staticcheck` | No findings |
| `govulncheck` | No known vulnerabilities |
| `go build ./...` | Passed |
| Docker | The image builds and the whole stack becomes healthy |
| API | `scripts/smoke.sh` and the [README example](../README.md#try-it) work against the Compose stack |
| Google Cloud | **Not tested.** Nothing has been deployed |

"Tests" counts top-level test functions. Many contain several cases. No load test has been run, so there are no throughput or latency figures.

## Run the tests

Unit tests need nothing but Go:

```sh
go test ./...
```

Integration tests need a real PostgreSQL server, and one also needs Redis. **They are skipped if these variables are not set**, so a passing run without them proves much less:

```sh
createdb gopay_test
export TEST_DATABASE_URL='postgres://localhost:5432/gopay_test?sslmode=disable'
export TEST_REDIS_URL=redis://localhost:6379/0
go test -race ./...
```

Each database test creates its own schema and drops it afterwards. The Redis test deletes its own keys.

To see which code is covered:

```sh
go test -coverpkg=./cmd/...,./internal/... -coverprofile=cover.out ./...
go tool cover -html=cover.out
```

## What is tested

| Where | What |
| --- | --- |
| Beside the code in `internal` and `cmd` | Configuration, tokens, business rules, HTTP responses, cache behavior, startup and shutdown |
| `tests` | Migrations up and down, SQL and constraints, and the complete API against PostgreSQL |
| `scripts/smoke.sh URL` | A running server from the outside: health, registration, login and balance |

The tests that matter most for money:

| Test | Proves |
| --- | --- |
| `TestConcurrentTransfersCannotOverspend` | Simultaneous transfers never spend more than the balance |
| `TestConcurrentTransfersDoNotDeadlock` | Transfers in all directions at once all finish |
| `TestTransferRollsBack` | A failure halfway leaves no trace |
| `TestConcurrentDuplicates` | The same request sent many times at once moves money once |
| `TestRetryAfterFailure`, `TestRetryAfterRestart` | Retrying with the same key is safe |
| `TestWrongCacheCannotCauseOverspending` | A wrong balance in Redis cannot approve a payment |
| `TestRedisUnavailable` | Balances and transfers work without Redis |

## CI/CD pipeline

```mermaid
flowchart LR
    push([Push to main or<br/>pull request]) --> test & vuln & stack
    subgraph ci [CI, automatic]
        test["Check, test and build"]
        vuln["Known vulnerabilities"]
        stack["Docker image and<br/>Compose stack"]
    end
    manual([Started by hand]) --> cfg
    subgraph cd [Deploy, prepared but never run]
        cfg["Check settings"] --> again["All CI checks"] --> image["Build and<br/>push image"] --> mig["Migrate"] --> cand["Start new version<br/>without traffic"] --> live["Switch traffic"]
    end
```

**CI** ([ci.yml](../.github/workflows/ci.yml)) runs on every pull request and every push to `main`. The main job does this in order, with PostgreSQL 18 and Redis 8 beside it:

1. Check out the code.
2. Install the Go version from `go.mod`.
3. Download dependencies, verify their checksums and check that `go.mod` is tidy.
4. Check formatting with `gofmt`.
5. Run `go vet`.
6. Run all tests. A skipped test counts as a failure, because it would mean the database was missing.
7. Run them again with the race detector.
8. Build both programs.

Two more jobs run beside it: `govulncheck`, and a build of the Docker image that starts the whole stack and runs the smoke test.

**Deployment** ([deploy.yml](../.github/workflows/deploy.yml)) is separate and never starts by itself. It has passed a syntax check but **has never run**, because no Google Cloud project exists yet. Without one, it stops at its first step. See [Automate releases](gcp-deployment.md#automate-releases).

Actions are pinned to exact commits, because a tag can be moved to different code. The workflows can only read the repository.
