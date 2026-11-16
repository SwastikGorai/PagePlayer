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
curl -X POST http://localhost:8081/admin/sites \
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
| `GET /v1/lookup` | Read-only: the length of an article's audio, if it exists, and the site's voice. The badge calls it on page load |
| `POST /v1/sites/{id}/revalidate` | Publish hook, authenticated with the site secret |
| `GET /audio/*` | Audio with Range support and immutable cache headers |
| `GET /feed/{slug}.xml` | Podcast RSS feed |
| `GET /badge.js` | The badge |
| `/admin/sites...` | Sites, keys, quotas, feed settings, jobs and revisions (`ADMIN_TOKEN`, port 8081) |
| `/admin/plans...`, `/admin/accounts...` | Plans; approve, suspend and re-plan accounts (`ADMIN_TOKEN`, port 8081) |
| `GET /v1/plans` | The public plans and the signup mode |
| `/v1/auth/...`, `/v1/me...` | Customer signup, login, email confirmation, password reset and their own sites (session cookie) |
| `GET /app/` | The customer dashboard: sign up, log in, sites, usage, account |
| `GET /console/` | The operator console: accounts, plans, sites, queue and health (asks for `ADMIN_TOKEN`, port 8081) |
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
| `migrate` | Apply pending database migrations and exit (`serve` also does this at startup) |

## Configuration

Every setting is an environment variable, documented in [.env.example](.env.example).
Secrets can come from files (`NAME_FILE=/path`). To use an external bucket instead of
Garage set `S3_ENDPOINT`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` and an empty
`S3_CREDENTIALS_FILE`. Set `TRUST_PROXY_HEADERS=true` only behind a reverse proxy you
control, so per-IP rate limits see the visitor's address.

## Running it for other people

Signups are off unless `SIGNUP_MODE` is set. With `approval`, a new account can log in but
cannot add a site until it is activated. With `open`, it can add a site as soon as its
email address is confirmed; `open` needs `SMTP_URL`, and the server refuses to start
without it. The landing page at `/` has a "Sign in" link to `/app/`. Customers use `/app/`; they see only their own sites, and cannot set quotas. Sites made through
`/admin/sites` belong to no account and behave as before.

Every account has a plan. A plan caps the number of sites, the characters synthesized per
calendar month across the account's sites, the new posts per day per site, and the TTS
engines. `0` means no cap and an empty engine list means every engine. A new account gets
the default plan; the first start creates one called `free` (1 site, 200,000 characters a
month, 20 new posts a day, Kokoro only). Change it, add plans, approve or suspend accounts
in the console at `http://localhost:8081/console/`. It asks for `ADMIN_TOKEN` and keeps it
for the browser tab only.

The console and everything under `/admin/` are served on port 8081 only; port 8080, the
one you put on the internet, answers 404 for them. Compose publishes 8081 on `127.0.0.1`,
so it is reachable from the server itself. To use it from elsewhere, forward the port over
SSH (`ssh -L 8081:127.0.0.1:8081 server`) or put it behind a VPN or a separate admin
domain. For testing from other devices, `make up-tunnel` opens a second quick tunnel to
8081 and prints its URL; anyone with that URL reaches the console's login, so the
`ADMIN_TOKEN` is then the only thing guarding it. The same over the API:

```sh
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://localhost:8081/admin/plans
curl -X PATCH http://localhost:8081/admin/plans/$PLAN_ID \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"chars_per_month":1000000,"max_sites":3}'
curl -H "Authorization: Bearer $ADMIN_TOKEN" "http://localhost:8081/admin/accounts?status=pending"
curl -X PATCH http://localhost:8081/admin/accounts/$ACCOUNT_ID \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"status":"active"}'
```

A customer's domain starts unverified, and the server fetches nothing from it. To verify,
the customer puts the badge on a page of that domain and presses "Check my page" in `/app/`
(`POST /v1/me/sites/{id}/verify-domain`): the server fetches that page and looks for the
badge tag with the site's key. One domain can be verified for one site only. Sites made
through `/admin/sites` skip this.

Deleting a site (`DELETE /v1/me/sites/{id}` or `DELETE /admin/sites/{id}`) removes its
audio files, posts, jobs and feed. Deleting an account deletes its sites the same way. The
characters an account used this month are kept when a site is deleted.

Set `SMTP_URL` and `MAIL_FROM` to send mail. With mail on, a new account gets a link to
confirm its address and cannot add a site before opening it, and "Forgot your password?"
on the login page mails a reset link. Signing up with an address that already has an
account answers the same as a new one and mails the owner instead. `approval` works
without mail: the console's "Reset link" button on an account gives you a link to pass on
by hand. `SIGNUP_EMAIL_DOMAINS_BLOCKED` refuses sign-ups from the listed email domains,
and `TERMS_URL` and `PRIVACY_URL` add links under the signup button.

Signup, login and reset are rate-limited per IP address. Behind a reverse proxy every
visitor has the proxy's address, so set `TRUST_PROXY_HEADERS=true` there or one busy
visitor locks everyone out.

## Hosting it on a domain

`deploy/hosted/` puts [Caddy](https://caddyserver.com) in front of the app. Caddy gets and
renews the TLS certificates itself. You need a server with Docker, ports 80 and 443 open,
and two DNS names that point at it: one for the public site and one for the console.

```sh
cp .env.example .env
```

Set these in `.env`:

```
POSTGRES_PASSWORD=<a long random value>
PUBLIC_DOMAIN=audio.example.com
CONSOLE_DOMAIN=console.example.com
ADMIN_TOKEN=<openssl rand -hex 32>
SIGNUP_MODE=approval
```

Then start it:

```sh
make up-hosted
```

The landing page, signup, the dashboard, the badge and the feeds are on
`https://audio.example.com`. The console is on `https://console.example.com/console/` and
nowhere else. The console's login is open to the internet and `ADMIN_TOKEN` is its only
guard, so make the token long and random. The overlay sets `PUBLIC_BASE_URL` from
`PUBLIC_DOMAIN` and turns on `TRUST_PROXY_HEADERS`; leave both out of `.env`. Session
cookies are marked `Secure` because the address is `https://`.

For `SIGNUP_MODE=open`, also set `SMTP_URL` and `MAIL_FROM`. `make down-hosted` stops the
stack and keeps the data. Everything that must survive is in two places: the Postgres
database (`docker compose exec postgres pg_dump -U pageplayer pageplayer`) and the audio
files in the `garage-data` and `garage-meta` volumes. Audio can be generated again from
the articles; accounts, sites and plans cannot, so back up the database.

When several accounts have jobs waiting, the queue serves them in turn, so one account
with many articles does not hold up the others. A visitor's click still goes ahead of
background work. The console's account list and each customer's dashboard show how much
audio the account stores.

## Development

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
web/shared        styles and helpers both pages use, served at /ui/
web/site          the landing page, playground and badge spec, served at /
```

Tests need ffmpeg and a Postgres to run completely; without them those tests skip.

```sh
docker run -d --name pp-test-pg -e POSTGRES_PASSWORD=test -p 54329:5432 postgres:17.6-bookworm
TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:54329/postgres?sslmode=disable" go test ./...
node --test web/badge/badge.test.mjs web/shared/ui.test.mjs
```

The `Makefile` wraps these: `make setup`, `make up`, `make up-tunnel`, `make test`; `make help`
lists them all.

Migrations are plain [goose](https://github.com/pressly/goose) files. Add
`migrations/<timestamp>_<name>.sql` with `-- +goose Up` and `-- +goose Down` sections.

## License

Apache-2.0 — see [LICENSE](LICENSE).
