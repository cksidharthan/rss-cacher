# rss-cacher

Follow YouTube channels, RSS feeds and subreddits from one place, and read them all in your own RSS reader. Each source
is polled, parsed (text, images, links, media) and stored, then served back as a clean RSS feed, optionally behind a
secret token.

Go backend (chi, PocketBase, OpenTelemetry), htmx frontend (templ + Tailwind), the same stack as lavender.

## How it works

| Category | What you give it                                   | Where the data comes from            | Polled          |
| -------- | -------------------------------------------------- | ------------------------------------ | --------------- |
| YouTube  | channel URL, `@handle`, channel id, playlist URL   | the public feed of the channel/list  | every 30 min    |
| RSS      | a feed URL, or a site URL (the feed is discovered) | the feed, with ETag / If-Modified    | every 30 min    |
| Reddit   | `r/name`                                           | the Reddit API (OAuth app)           | every 30 sec    |

Every source is stored with its items: title, link, author, plain text, sanitized HTML, images, links, media
enclosures and source specific extras (like the score of a Reddit post). The newest `MAX_ITEMS_PER_SOURCE` are kept.
A source that fails is retried with a backoff and shows its error in the UI. The last good items keep being served.

## Reading the feeds

Every source has a feed at `/feed/<slug>`. Copy the address from the UI into your reader.

Whether a feed needs auth is a setting **per source**, changed in the UI at any time without a restart:

- **Require token on**: the address is `/feed/<slug>?token=<secret>`. A request without or with a wrong token gets a 404,
  the same as a feed that does not exist. A reader that can send headers can use `Authorization: Bearer <secret>`.
  *New token* in the UI replaces the secret, the old address stops working.
- **Require token off**: anyone with `/feed/<slug>` can read it.

`FEED_AUTH_DEFAULT` sets what new sources start with (default: on).

## The UI

Sign in at `/`. Add, pause, refresh, delete sources, flip the token setting, and copy feed addresses.

### Admin and registration

The first account to register is the **admin**. An installation from before the admin existed makes its earliest
account the admin. Only the admin sees **Settings**, where they can:

- turn **Allow new registrations** on or off. Registration is closed after the first account, `REGISTRATION_OPEN` is only
  the default until the admin changes it. Accounts made later are not admins, they can manage sources but not settings.
- save the **Reddit credentials**, see below
- export and import the data

## Settings: export and import

*Settings* in the top bar has a **Data** section.

- **Export** downloads one JSON file with every source (category, target, paused state, token setting and the token
  itself) and, optionally, all stored items. The file holds the secret tokens, keep it like a password.
- **Import** restores such a file, on this or another instance. New sources are made with the tokens from the file, so
  the feed addresses in your reader keep working. A source that is followed already (same category and target) keeps its
  settings, only its missing items are added, so importing the same file twice changes nothing.

## Reddit setup

Create an app of type **script** at <https://www.reddit.com/prefs/apps>, then enter its client id and secret, and a
descriptive user agent, in **Settings → Reddit**. Saving tests them with Reddit right away. The secret is stored
encrypted, with `SECRET_KEY` (`openssl rand -base64 32`), or with a key that is made in the data directory when it is not
set, so keep that key with the backups of the data. Credentials saved in the UI are used instead of
`REDDIT_CLIENT_ID`, `REDDIT_CLIENT_SECRET` and `REDDIT_USER_AGENT`, which still work as the fallback. The client uses the app-only OAuth flow and follows the
rate limit headers of the API, so many subreddits at a 30 second interval stay under the limit.

## Configuration

See `.env.example`, and `pkg/config/config.go` for all the variables. Notable ones:

| Variable                                          | Default | Meaning                                         |
| ------------------------------------------------- | ------- | ----------------------------------------------- |
| `PUBLIC_URL`                                      |         | address shown for the feeds, from the request when empty |
| `POLL_INTERVAL_FEEDS` / `POLL_INTERVAL_REDDIT`    | 30m/30s | polling interval per category                   |
| `POLL_WORKERS`                                    | 4       | sources polled at the same time                 |
| `MAX_ITEMS_PER_SOURCE` / `FEED_ITEM_LIMIT`        | 500/100 | items kept / items per served feed              |
| `FEED_AUTH_DEFAULT`                               | true    | token required for new sources                  |
| `REGISTRATION_OPEN`                               | false   | default of the registration setting             |
| `SECRET_KEY`                                      |         | seals the saved secrets, made when empty        |
| `OTEL_ENABLED`, `OTEL_HOST`, `OTEL_PORT`          | false   | export traces, metrics and logs over OTLP gRPC  |

## Observability

Traces for requests and polls, structured logs with trace ids, and metrics (`rsscacher.poll.*`, `rsscacher.feed.requests`,
`rsscacher.sources.*`, http and runtime metrics). The compose file runs `grafana/otel-lgtm` next to the app.

## Development

```sh
task dev-setup   # tools
task run         # templ generate, tailwind build, go run
task test
task lint
```

The templ output (`*_templ.go`) and the stylesheet (`pkg/ui/static/app.css`) are committed, as the stylesheet is embedded
into the binary. Run `task generate` after changing a `.templ` file or a class.

## Running with Docker

```sh
docker compose -f deploy/docker-compose.local.yaml up --build   # build locally
docker compose -f deploy/docker-compose.yaml up -d              # published image
```

Data lives in the `rss-cacher-data` volume. Grafana is on <http://localhost:3000>.
