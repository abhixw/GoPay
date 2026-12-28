# Why Go, and how GoPay uses it

## Why Go suits this project

- **Handling many requests at once is built in.** The standard HTTP server gives every connection its own lightweight thread, so ordinary code can wait for the database without blocking other requests.
- **Failures are visible.** Functions return errors as values. In a payment system, "what happens if this step fails?" must be answered at every step.
- **Deployment is simple.** The result is one program with no runtime to install, which keeps the container small and gives it fewer parts to patch.
- **The essentials are in the standard library**: HTTP, JSON, structured logs, cryptographic hashes and testing with a race detector.

### Compared with alternatives

All of these can run a payment backend well. Team experience often matters more than the language.

| Language | Strengths | Why Go here |
| --- | --- | --- |
| Java, Kotlin (Spring) | Very mature, with rich libraries for finance and transactions | Less framework to learn, and dependencies are connected in plain code |
| Node.js, TypeScript | One language for frontend and backend, huge ecosystem | Integers are exact 64-bit by default. JavaScript's `number` is exact only up to 2^53 |
| Python | Quick to write, strong in data work | The compiler checks types before the program runs |
| Rust | Memory safety without garbage collection, finer control | Simpler to learn. This service mostly waits for its database |

This project includes no benchmark against other languages, so it makes no speed claims.

## Go concepts in the code

| Concept | Where | How it is used |
| --- | --- | --- |
| Goroutines | [server.go](../cmd/server/server.go), `serve` | The HTTP server runs in its own goroutine while `serve` waits for a stop signal. `net/http` also starts one per connection |
| Channels and `select` | [server.go](../cmd/server/server.go), `serve` | `serveErr` carries the server's result. `select` waits for either a server failure or a stop signal |
| Interfaces | [repository.go](../internal/repository/repository.go), [transfer.go](../internal/handler/transfer.go) | Each layer declares only the methods it needs, such as `Transferrer`. Tests can supply fakes |
| Structs | [models.go](../internal/models/models.go) | Domain types such as `Wallet` and `LedgerEntry`. Responses use separate structs, so a new model field is never exposed by accident |
| Pointers | [models.go](../internal/models/models.go), `Transaction.FromWalletID` | A nil pointer means "no value", such as the sender of a deposit. Repositories also fill in generated IDs through pointers |
| Context | [timeout.go](../internal/middleware/timeout.go), every service and repository | Carries the 10-second deadline and cancellation from the request to the SQL query |
| Error handling | [errors.go](../internal/service/errors.go), [handler/errors.go](../internal/handler/errors.go) | Errors are wrapped with `%w` and recognized with `errors.Is` and `errors.As`. Only `writeError` turns them into HTTP responses |
| Closures | [transactor.go](../internal/repository/postgres/transactor.go), `WithinTx` | The caller passes a function. Returning an error rolls everything back |
| `defer` | [main.go](../cmd/server/main.go), `run` | Closes the database pool and Redis client on every way out |
| Embedded files | [migrations.go](../migrations/migrations.go) | `go:embed` compiles the SQL migrations into the program |

### Concurrency

The application code starts only one goroutine and has no shared mutable state between requests. That is deliberate. Several instances can run at once, so a Go mutex could not protect a balance: it works only inside one process. PostgreSQL row locks work across all of them. See [money transfers](architecture.md#money-transfer-flow).

The integration tests do start many goroutines, to send simultaneous transfers and check that no money is lost or created.

### net/http and Gin

Gin adds routing, route groups, middleware and JSON helpers on top of `net/http`. The server underneath is a standard `http.Server`, because Go's default has no time limits. `newServer` sets them for reading headers (5 s), reading a request (10 s), writing a response (15 s) and idle connections (60 s).

Middleware order matters, and is set in [routes.go](../internal/routes/routes.go): logging, panic recovery, body limit, deadline. Protected routes then add the token check.

### Modules and dependencies

`go.mod` lists each dependency with an exact version, and `go.sum` holds their checksums. CI runs `go mod verify`, `go mod tidy -diff` and a vulnerability scan.

| Module | Purpose |
| --- | --- |
| `gin-gonic/gin` | HTTP routing |
| `jackc/pgx` | PostgreSQL driver and connection pool |
| `pressly/goose` | Migrations |
| `redis/go-redis` | Redis client |
| `golang-jwt/jwt` | Access tokens |
| `golang.org/x/crypto` | bcrypt |
| `alicebob/miniredis` | In-memory Redis, in tests only |

There is no ORM or dependency injection framework. The SQL is written by hand, so locking is easy to see, and `main.go` connects the layers.
