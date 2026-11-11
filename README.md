# PagePlayer

PagePlayer is an open-source, self-hosted article-to-podcast service. A site owner
pastes one `<script>` badge into their pages; a visitor clicks it and hears the article
read aloud. The same audio is published as an RSS feed that podcast apps can subscribe to.

Everything runs on one machine, CPU only: a Go service, Postgres, an S3-compatible blob
store (Garage by default) and a Python text-to-speech sidecar (Kokoro by default).

## Quick start

```sh
cp .env.example .env          # set POSTGRES_PASSWORD and ADMIN_TOKEN
docker compose up -d
docker compose run --rm app doctor
```

The first start downloads the Kokoro weights into a volume; later starts are offline.

Create a site (the response shows the site secret once):

```sh
curl -X POST http://localhost:8080/admin/sites \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"slug":"blog","name":"My Blog","domains":["blog.example.com"]}'
```

Put the badge on the site's pages, using the `site_key` from that response:

```html
<script async src="https://audio.example.com/badge.js" data-site-key="pk_..."></script>
```

The feed is at `/feed/blog.xml`. See [web/badge/README.md](web/badge/README.md) for the
badge's attributes and the Content-Security-Policy it needs.

## How it works

1. The badge sends `{site_key, url}` to `POST /v1/resolve`. It never sends page text.
2. If the article already has audio, the answer is `ready` with an `audio_url`. Otherwise
   a job is queued and the answer is `preparing` with a `job_id` to poll at `/v1/jobs/{id}`.
   Concurrent first visitors share one job.
3. The worker fetches the page (registered domains only, never private addresses),
   extracts the article, splits it into chunks, synthesizes the chunks it has not cached,
   and stitches one MP3. Editing a paragraph re-synthesizes only that paragraph.
4. Segments are playable as soon as they are stored, so audio starts before the whole
   article is done.

## API

The full description is served at `/openapi.yaml`
([source](internal/api/openapi.yaml)).

| Route | Purpose |
|---|---|
| `POST /v1/resolve` | Ask for an article's audio: `ready`, `ready` + `stale`, `preparing`, `failed` or `quota_exceeded` |
| `GET /v1/jobs/{id}` | Poll a job; lists the segments that are ready |
| `POST /v1/sites/{id}/revalidate` | Publish hook, authenticated with the site secret |
| `GET /audio/*` | Audio with Range support and immutable cache headers |
| `GET /feed/{slug}.xml` | Podcast RSS feed |
| `GET /badge.js` | The badge |
| `/admin/sites...` | Sites, keys, quotas, feed settings, jobs and revisions (`ADMIN_TOKEN`) |
| `GET /healthz` | Liveness, with dependency states in the body |

## Commands

`podcastd` is the single binary; in Compose run them as `docker compose run --rm app <command>`.

| Command | Purpose |
|---|---|
| `serve` | The API and the worker (default) |
| `doctor` | Check the database, blob store, ffmpeg and TTS endpoints |
| `benchmark --endpoint URL --cores N` | Measure a sidecar's speed |
| `extract URL` | Print the article text the worker would read |
| `synth article.txt` | Turn a text file into one MP3 |
| `enqueue --site SLUG URL`, `status JOB_ID` | Queue and inspect jobs |
| `prewarm --site SLUG` | Crawl the site's sitemap and queue low-priority jobs |
| `sweep` | Delete expired jobs, revisions and segments |

## Configuration

Every setting is an environment variable, documented in [.env.example](.env.example).
Secrets can come from files (`NAME_FILE=/path`). To use an external bucket instead of
Garage set `S3_ENDPOINT`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` and an empty
`S3_CREDENTIALS_FILE`. Set `TRUST_PROXY_HEADERS=true` only behind a reverse proxy you
control, so per-IP rate limits see the visitor's address.

## Development

```
cmd/podcastd      entry point: commands, wiring, server
internal/api      HTTP transport: gin routes, handlers, DTOs, middleware
internal/service  use cases: resolve, jobs, sites, feed, health
internal/worker   job pipeline, TTS provider pool, sweep, sitemap pre-warm
internal/queue    Postgres job queue (leases, dedup, LISTEN/NOTIFY)
internal/store    Postgres repositories and the S3 blob store
internal/extract  SSRF-guarded fetcher and article extraction
internal/audio    text normalizer, chunker, ffmpeg wrapper
internal/feed     RSS builder
internal/tts      sidecar client
migrations        goose SQL migrations, applied at startup
sidecar           Python TTS server
web/badge         the badge
web/site          the project website (static, no build step)
```

Tests need ffmpeg and a Postgres to run completely; without them those tests skip.

```sh
docker run -d --name pp-test-pg -e POSTGRES_PASSWORD=test -p 54329:5432 postgres:17.6-bookworm
TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:54329/postgres?sslmode=disable" go test ./...
node --test web/badge/badge.test.mjs
```

Migrations are plain [goose](https://github.com/pressly/goose) files. Add
`migrations/<timestamp>_<name>.sql` with `-- +goose Up` and `-- +goose Down` sections.

## License

Apache-2.0 — see [LICENSE](LICENSE).
