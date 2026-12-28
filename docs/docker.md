# Docker

Docker packages the app with everything it needs, so the same image runs on a laptop, in CI and on Cloud Run. Docker Compose adds PostgreSQL and Redis, so nobody has to install them.

## The image

The [Dockerfile](../Dockerfile) has two stages:

1. **Build.** The official Go image downloads dependencies and compiles `server` and `migrate`. Dependencies are copied first, so Docker can reuse them when only the code changes.
2. **Production.** Only the two programs are copied into a "distroless" base image, which has no shell or package manager and runs as a non-root user.

The source code and compiler are left behind. This gives an image of about 15 MB compressed, with less for an attacker to use. `.dockerignore` blocks everything except the files the build needs, so secrets cannot end up in the image by accident.

## The Compose stack

```mermaid
flowchart LR
    you([You]) -->|localhost:8080| app
    subgraph net [Private Compose network]
        migrate[migrate<br/>runs once] --> pg[(postgres)]
        app[app] --> pg
        app -.-> redis[(redis)]
    end
    pg --- vol[/postgres-data volume/]
```

| Service | Details |
| --- | --- |
| `app` | The server. Starts once PostgreSQL is healthy and the migrations have succeeded |
| `migrate` | Applies the migrations, then exits |
| `postgres` | PostgreSQL 18. Data is kept in the `postgres-data` volume |
| `redis` | Redis 8, limited to 64 MB. Nothing is saved, because it is only a cache |

- **Networking:** containers find each other by service name, such as `postgres:5432`. Only the app has a port on your machine, and only for local connections.
- **Health checks:** PostgreSQL uses `pg_isready`, Redis `redis-cli ping`, and the app calls its own `/ready` with `server healthcheck`, because the image has no `curl`.
- **Security:** the app's file system is read-only and it has no Linux capabilities.
- **Settings** come from `.env`. See [configuration](configuration.md#docker-compose-only).

## Commands

Create `.env` first, as shown in the [README](../README.md#run-with-docker).

| Command | Purpose |
| --- | --- |
| `docker compose up --build` | Rebuild the image if needed and start everything. Add `-d` to run in the background |
| `docker compose ps -a` | Show each container and its health |
| `docker compose logs -f` | Follow all logs. Add `app` for one service |
| `docker compose exec postgres psql -U gopay` | Open a database shell |
| `docker compose down` | Stop and remove the containers. Your data is kept |
| `docker compose down -v` | Also remove the volume |

> **Warning:** `docker compose down -v` permanently deletes the local database, including all users, wallets and transfers.
