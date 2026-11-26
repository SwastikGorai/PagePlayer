# Development

## Layout

```
cmd/podcastd      entry point: commands, wiring, server
internal/api      HTTP transport: gin routes, handlers, DTOs, middleware
internal/service  use cases: resolve, jobs, sites, feed, health
internal/worker   job pipeline, TTS provider pool, sweep, sitemap pre-warm
internal/queue    Postgres job queue (leases, dedup, LISTEN/NOTIFY)
internal/store    Postgres repositories and the S3 blob store
internal/mailer   SMTP sender for confirmation and reset mail
internal/extract  SSRF-guarded fetcher and article extraction
internal/audio    text normalizer, chunker, ffmpeg wrapper
internal/feed     RSS builder
internal/tts      sidecar client
migrations        goose SQL migrations, applied at startup
sidecar           Python TTS server
web/badge         the badge
web/app           the customer dashboard, served at /app/
web/console       the operator console, served at /console/ on port 8081
web/picker        the selector picker injected into the preview frame
web/shared        styles and helpers both pages use, served at /ui/
web/site          the landing page, playground and badge spec, served at /
deploy            the Garage bootstrap, the hosted (Caddy) overlay and the Cloudflare Tunnel overlay
examples/blog     a test blog with the badge
```

The web pages have no build step: the Go binary embeds the files and serves them as they
are.

## Running it locally

```sh
make setup      # create .env, build the images, start the test database
make up         # start everything
make frontend   # rebuild and restart the app after a change
make logs
```

[Commands](commands.md) lists the rest.

## Tests

The Go tests need ffmpeg and a Postgres to run completely; without them those tests skip.

```sh
docker run -d --name pp-test-pg -e POSTGRES_PASSWORD=test -p 54329:5432 postgres:17.6-bookworm
TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:54329/postgres?sslmode=disable" go test ./...
node --test web/badge/badge.test.mjs web/shared/ui.test.mjs web/shared/settings.test.mjs web/shared/selector.test.mjs web/site/site.test.mjs
```

`make test` runs both. `make test-sidecar` runs the Python sidecar's tests and needs `uv`.

The badge has a size budget: its Go test fails when `badge.js` is over 25 KB gzipped.

## Migrations

Migrations are plain [goose](https://github.com/pressly/goose) files. Add
`migrations/<timestamp>_<name>.sql` with `-- +goose Up` and `-- +goose Down` sections.
`serve` applies pending migrations at startup; `migrate` applies them and exits.
