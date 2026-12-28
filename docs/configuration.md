# Configuration

All settings are environment variables. The app checks them at startup and exits with a message naming the variable if one is wrong. It does not read `.env` itself: Compose does, or your shell does with `set -a; source .env; set +a`.

## Server

| Variable | Default | Description |
| --- | --- | --- |
| `DATABASE_URL` | **required** | PostgreSQL connection URL. **Secret** if it contains a password |
| `JWT_SECRET` | **required** | **Secret.** Signs access tokens; at least 32 bytes. Generate it with `openssl rand -hex 32` |
| `JWT_ACCESS_TTL` | `15m` | How long an access token lasts |
| `REDIS_URL` | none | `redis://` or `rediss://` (TLS) URL. Caching is off if empty. **Secret** if it contains a password |
| `BALANCE_CACHE_TTL` | `30s` | How long a balance stays cached |
| `APP_NAME` | `gopay` | Name shown by `/health` and `/api/v1/status` |
| `APP_ENV` | `development` | `development` or `production` |
| `PORT` | `8080` | HTTP port |
| `SHUTDOWN_TIMEOUT` | `10s` | Time allowed for running requests to finish when stopping |

Durations look like `30s`, `15m` or `1h`.

## Database connections

Used by both `server` and `migrate`.

| Variable | Default | Description |
| --- | --- | --- |
| `DB_MAX_CONNS` | `10` | Most connections one instance opens |
| `DB_MIN_CONNS` | `2` | Connections kept open when idle |
| `DB_MAX_CONN_LIFETIME` | `1h` | Age at which a connection is replaced |
| `DB_MAX_CONN_IDLE_TIME` | `30m` | Idle time before an extra connection closes |
| `DB_CONNECT_TIMEOUT` | `5s` | Time allowed to reach the database at startup |
| `PGPASSWORD` | none | **Secret.** Password, if `DATABASE_URL` does not contain one |

`DB_MAX_CONNS` multiplied by the number of instances must stay below PostgreSQL's `max_connections`.

## Docker Compose only

| Variable | Default | Description |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | **required** | **Secret.** Password for the PostgreSQL container. Read only when its data is first created |
| `APP_PORT` | `8080` | Port on your machine |

From `.env`, Compose also uses `JWT_SECRET`, `JWT_ACCESS_TTL`, `APP_ENV` and `BALANCE_CACHE_TTL`. It sets the database and Redis URLs itself and ignores the other values.

## Tests only

| Variable | Description |
| --- | --- |
| `TEST_DATABASE_URL` | PostgreSQL server for the integration tests. They are skipped without it |
| `TEST_REDIS_URL` | Redis server for the test that uses a real one |

## Handling secrets

Never commit `.env`; Git and Docker both ignore it. On Google Cloud, secrets come from [Secret Manager](gcp-deployment.md#3-secrets). Changing `JWT_SECRET` signs everyone out.
