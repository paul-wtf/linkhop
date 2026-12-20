# linkhop backend (Go)

The Go port of the linkhop backend in `../backend`. It serves the same HTTP
API, reads the same environment variables and shares the same Postgres
schema and Redis keys, so both backends can run against one database and one
Redis during the switch.

Everything ships as one binary, `linkhop`, with the server and the admin
commands as subcommands.

## Running locally

Start Postgres and Redis, for example with the compose file of the Python
backend:

```bash
docker-compose -f ../backend/docker-compose.yml up -d
```

Apply the schema, then start the server on port 8080:

```bash
go run . migrate
go run . serve
```

`serve` is also what runs when no subcommand is given. The server does not
apply migrations on start; run `linkhop migrate` first, as a deploy job or by
hand. `migrate` is safe to repeat and also works on a database the Python
backend set up with Alembic.

Settings come from the environment. A `.env` file in the working directory
is read as well; a variable that is already set in the environment wins
over the file.

## Tests

```bash
go test -race ./...
```

Tests that need Postgres skip unless `LINKHOP_TEST_DATABASE_URL` points at a
database they may create schemas in:

```bash
podman run -d --rm -p 127.0.0.1:55432:5432 \
  -e POSTGRES_USER=linkhop -e POSTGRES_PASSWORD=linkhop -e POSTGRES_DB=linkhop \
  docker.io/postgres:16-alpine
LINKHOP_TEST_DATABASE_URL=postgres://linkhop:linkhop@127.0.0.1:55432/linkhop go test -race ./...
```

## Configuration

Names are case-insensitive. Where a setting has two names, the first one
set is used.

| Env var | Default | Notes |
| --- | --- | --- |
| `LINKHOP_DATABASE_URL` | `postgresql+asyncpg://linkhop:linkhop@localhost:5432/linkhop` | The `+asyncpg` driver suffix is dropped, so the Python value works unchanged. |
| `LINKHOP_REDIS_URL` | `redis://localhost:6379/0` | |
| `LINKHOP_ADDR` | `:8080` | Listen address. Go backend only. |
| `LINKHOP_LOG_LEVEL` | `INFO` | `DEBUG`, `INFO`, `WARNING` (or `WARN`), `ERROR`. Logs are JSON on stdout. |
| `LINKHOP_RATE_ANONYMOUS` / `LINKHOP_RATE_ANONYMOUS_PER_MINUTE` | `20` | Requests per minute without an API key. |
| `LINKHOP_RATE_WITH_KEY` / `LINKHOP_RATE_WITH_KEY_PER_MINUTE` | `300` | Requests per minute with an API key, unless the key has its own limit. |
| `LINKHOP_CACHE_TTL` / `LINKHOP_CACHE_TTL_SECONDS` | `604800` (7 days) | Redis cache TTL in seconds. |
| `LINKHOP_ENABLE_SPOTIFY`, `_DEEZER`, `_TIDAL`, `_YOUTUBE_MUSIC`, `_APPLE_MUSIC`, `_BANDCAMP`, `_SOUNDCLOUD`, `_QOBUZ` | all `true` | Turn single services off. |
| `LINKHOP_SPOTIFY_CLIENT_ID`, `LINKHOP_SPOTIFY_CLIENT_SECRET` | empty | Spotify is skipped, with a warning in the log, unless both are set. |
| `LINKHOP_TIDAL_CLIENT_ID`, `LINKHOP_TIDAL_CLIENT_SECRET` | empty | Tidal is skipped, with a warning, unless both are set. |
| `LINKHOP_TIDAL_COUNTRY` | `DE` | Tidal catalogue country. |
| `LINKHOP_SOUNDCLOUD_CLIENT_ID` | empty | Without it SoundCloud resolves links but finds nothing. |
| `LINKHOP_QOBUZ_APP_ID` | empty | Qobuz is skipped, with a warning, unless it is set. |
| `LINKHOP_APPLE_MUSIC_STOREFRONT` | `de` | Apple Music country catalogue for lookups and generated links. |
| `LINKHOP_FRONTEND_URL` | empty | Where the backend fetches the frontend's `index.html` to serve `/c/<id>` with link-preview tags. Empty: `/c/<id>` answers with a small forwarding page. |
| `LINKHOP_DISCORD_PUBLIC_KEY` | empty | Public key (hex) of a Discord application. Set: the backend answers its commands at `/api/v1/discord/interactions`. |
| `LINKHOP_CORS_ALLOW_ORIGINS` | `*` | Comma-separated origins, or `*`. |
| `LINKHOP_FORWARDED_ALLOW_IPS` | `127.0.0.1` | Comma-separated addresses or CIDRs of proxies whose `X-Forwarded-For` and `X-Forwarded-Proto` are trusted. `*` trusts everyone. |

## Commands

```text
linkhop serve                       run the HTTP server (the default)
linkhop migrate                     apply the database migrations
linkhop key create [--note text] [--override n]
linkhop key list
linkhop key revoke <id>
linkhop discord register --app-id id [--token token] [--guild-id id]
linkhop discord unregister --app-id id [--token token] --guild-id id
linkhop openapi [-o file]           write the OpenAPI document
linkhop healthcheck                 exit 0 if the local server at LINKHOP_ADDR is healthy
```

`key create` prints the key's id and its plaintext once; only a hash is
stored. `--override` gives the key its own per-minute limit (at least 1).
`key revoke` exits 1 if no key has that id.

`discord register` registers the bot's commands globally, or for one server
with `--guild-id` (which shows up at once). `discord unregister` removes a
server's own copy. `--token` defaults to `$DISCORD_BOT_TOKEN`.

`openapi` prints the same document the server serves at
`/api/v1/openapi.json`; the frontend generates its API types from it.

## Shutdown

On SIGINT or SIGTERM the server stops accepting connections and gives
running requests 20 seconds to finish; connections still open after that are
closed. It then waits for Discord follow-up messages that are still being
sent, which can take up to 5 minutes, and closes Postgres and Redis last.
That wait has no limit of its own: in Kubernetes,
`terminationGracePeriodSeconds` bounds it, as it did for uvicorn. A second
signal ends the process at once.

## Container image

```bash
docker build -t linkhop-backend-go .
docker run --rm -p 8080:8080 \
  -e LINKHOP_DATABASE_URL=postgres://linkhop:linkhop@db:5432/linkhop \
  -e LINKHOP_REDIS_URL=redis://redis:6379/0 \
  linkhop-backend-go
```

The image is distroless and runs as a non-root user. Its default command is
`serve`; any other subcommand can be given instead, such as
`docker run … linkhop-backend-go migrate`. The image's health check runs
`linkhop healthcheck`, which asks the server at `LINKHOP_ADDR` (an
unspecified host such as `:8080` means 127.0.0.1).

`--build-arg VERSION=1.2.3` sets the version the binary reports in its
OpenAPI document and start-up log; without it the image reports `0.0.0`.
