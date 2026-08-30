# rss-cacher
A simple application that stores the last fetched rss data and serve it in case the original rss website has intermittent issues.

## How it works

1. Register a feed (via the UI, or `POST /feeds`) with a unique `name` and a
   `feed_url`. By default the server fetches `feed_url` immediately and
   validates that it's a well-formed RSS (`<rss>`) or Atom (`<feed>`) document
   before saving anything - many "RSS" URLs, notably Reddit's `/r/*.rss`
   endpoints, actually serve Atom. Pass `"validate": false` (or uncheck
   "Validate before adding" in the UI) to skip this and save the feed
   immediately instead; the scheduler performs the first real validation
   shortly after.
2. A background scheduler refetches every active feed roughly every
   `FETCH_INTERVAL` (default 10 minutes), randomized by up to `+/-FETCH_JITTER`
   per cycle so feeds don't all hit their upstream server at the same moment
   and risk getting rate limited. Each fetch retries with exponential backoff
   (`FETCH_MAX_RETRIES`, `FETCH_RETRY_BASE_DELAY`) before giving up for that
   cycle. Every fetch - whether triggered at creation or by the scheduler -
   updates `is_valid`/`validated_at`: a response that isn't a real RSS/Atom
   document flips `is_valid` to `false`; a purely network-level failure
   (timeout, DNS, non-2xx) leaves it at whatever it was last confirmed to be.
3. `GET /rss/<name>` always serves the last **successfully** fetched content,
   byte-for-byte, with the original `Content-Type`. If the upstream feed is
   temporarily down, callers keep getting the last good copy instead of an
   error - that's the whole point.

## UI

A small Nuxt admin UI (`frontend/`) is embedded into the Go binary and served
at `/`. Register or log in, then add/remove feeds, see their fetch/validation
status, and import or export an OPML subscription list. It's a thin client
over the same API described below - nothing it does isn't also available
directly via `curl`.

## Endpoints

- `POST /register` - create an account (`{"name", "username", "password"}`), returns a session token
- `POST /login` - authenticate (`{"username", "password"}`), returns a session token
- `POST /logout` - invalidate the current session token (requires auth)
- `POST /feeds` - register a feed (`{"name": "neovim", "feed_url": "https://reddit.com/r/neovim.rss", "validate": true}`) (requires auth)
- `GET /feeds` / `GET /feeds/{name}` - inspect configured feeds, their fetch status, and validation state (requires auth)
- `DELETE /feeds/{name}` - stop tracking a feed (requires auth)
- `GET /opml/export` - download every configured feed as an OPML document (requires auth)
- `POST /opml/import` - add every `<outline xmlUrl="...">` entry from an OPML document (`{"opml": "<xml>", "validate": true}`); feeds already tracked by URL are skipped, others get a name derived from their outline title/text (requires auth)
- `GET /rss/{name}` - serve the cached feed content (public, unauthenticated)
- `GET /healthz` - health check
- `http://localhost:8080/docs` - API documentation
- `http://localhost:8080/openapi.json` - OpenAPI spec

"Requires auth" means an `Authorization: Bearer <token>` header with a token
from `/login` or `/register`. Registration is open to anyone who can reach
the server - if you're exposing this to the internet, put it behind your own
network controls (firewall, reverse-proxy auth, etc).

## Configuration

See `pkg/config/config.go` for the full list of environment variables (also
loaded from a local `.env` file). Notable ones:

- `FETCH_INTERVAL` / `FETCH_JITTER` - refetch cadence and randomization window.
- `FETCH_ALLOW_PRIVATE_NETWORKS` - by default, feed URLs resolving to a
  loopback/private/link-local address are rejected (an SSRF guard, since this
  service repeatedly fetches user-supplied URLs). Set to `true` only if you
  deliberately want to cache a feed on your internal network.

## Running locally

```sh
task run
```

This builds the frontend (`frontend/dist`, embedded via `frontend/embed.go`)
before starting the Go binary. For frontend-only iteration with hot reload,
run `task run` in one terminal and `task frun` in another (proxies API calls
to `localhost:8080`, see `frontend/nuxt.config.ts`).

## Running with Docker

```sh
docker compose -f deploy/docker-compose.yaml up -d
```

Builds the image locally from `deploy/Dockerfile` by default (drop `build:`
from the compose file, or run with `--no-build`, to just pull
`ghcr.io/cksidharthan/rss-cacher:latest` instead - see
`.github/workflows/docker.yaml` for how that image is published). Data
(feeds, users, cached content) persists in the `rss-cacher-data` named
volume across restarts and upgrades. Override any setting via a `.env` file
next to the compose file (e.g. `HTTP_SERVER_PORT`, `LOG_LEVEL`, `OTEL_*`) -
see the file for the full list of overridable variables.
