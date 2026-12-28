# Troubleshooting

Start with the logs. Every request has one line with its status, and server faults include an `error` field that clients never see.

```sh
docker compose ps -a
docker compose logs app migrate
```

## Starting

| Message | Cause and fix |
| --- | --- |
| `set JWT_SECRET in .env` or `set POSTGRES_PASSWORD in .env` | Compose found no value. Create `.env` as shown in the [README](../README.md#run-with-docker) |
| `DATABASE_URL is required` | The variable is not set. Without Docker, run `set -a; source .env; set +a` first |
| `JWT_SECRET is required and must be at least 32 bytes` | Generate one with `openssl rand -hex 32` |
| `password authentication failed` in Compose | `POSTGRES_PASSWORD` changed after the data was created. Restore the old value, or run `docker compose down -v`, which **deletes all data** |
| `address already in use` or `port is already allocated` | Another program uses port 8080. Set `APP_PORT` in `.env` with Docker, or `PORT` without it |
| `connection refused` | PostgreSQL is not running, or the host or port in `DATABASE_URL` is wrong |
| `relation "users" does not exist` in the logs | The migrations have not run. Use `go run ./cmd/migrate up`; Compose does it for you |
| `redis is unreachable; continuing without cached balances` | Only a warning. Everything works, but balances come from PostgreSQL |

## Using the API

| Problem | Cause and fix |
| --- | --- |
| 401 `UNAUTHORIZED` | The header must be `Authorization: Bearer <token>` |
| 401 `TOKEN_EXPIRED` | Tokens last 15 minutes. Log in again |
| 401 after a restart | `JWT_SECRET` changed, so older tokens are no longer valid |
| 400 `amount must be a whole number` | Send paise as a number: `25050`, not `250.50` or `"25050"` |
| 422 `INSUFFICIENT_BALANCE` for a new user | Wallets start empty. Add [test money](../README.md#try-it) |
| Test money does not show up | Up to 30 seconds of caching: `dev-deposit.sql` changes the database directly and does not clear the cache |
| 422 `IDEMPOTENCY_KEY_REUSED` | Use a new key for each new payment |
| 503 `TIMEOUT` on a transfer | The outcome is unknown. Retry with the **same** key |
| 503 from `/ready` | The database is unreachable. The app recovers by itself once it is back |

## Tests and CI

| Problem | Cause and fix |
| --- | --- |
| Tests pass suspiciously fast | The integration tests were skipped. Set [`TEST_DATABASE_URL`](testing.md) |
| CI fails at formatting | Run `gofmt -w .` |
| CI fails at "Download dependencies" with a diff | Run `go mod tidy` and commit `go.mod` and `go.sum` |
| CI fails at "Known vulnerabilities" without a code change | A new vulnerability was published. Update the module or Go version it names |

## Maintenance

Nothing deletes expired idempotency keys yet. They do no harm, but they take up space. This is safe to run at any time:

```sql
DELETE FROM idempotency_keys WHERE expires_at <= now();
```

To check that every balance matches its ledger, run this. It should return no rows:

```sql
SELECT w.id, w.balance, COALESCE(sum(l.amount), 0) AS ledger
FROM wallets w LEFT JOIN ledger_entries l ON l.wallet_id = w.id
GROUP BY w.id
HAVING w.balance <> COALESCE(sum(l.amount), 0);
```
