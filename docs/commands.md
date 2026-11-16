# Commands

## podcastd

`podcastd` is the single binary. In Compose, run a command as
`docker compose run --rm app <command>`.

| Command | Purpose |
|---|---|
| `serve` | The API and the worker (default) |
| `doctor` | Check the database, blob store, ffmpeg and TTS endpoints |
| `healthcheck` | Exit 0 when a local server answers `GET /healthz`, 1 otherwise |
| `benchmark --endpoint URL --cores N` | Measure a sidecar's speed |
| `extract URL` | Print the article text the worker would read |
| `synth article.txt` | Turn a text file into one MP3 |
| `enqueue --site SLUG URL`, `status JOB_ID` | Queue and inspect jobs |
| `prewarm --site SLUG` | Crawl the site's sitemap and queue low-priority jobs |
| `sweep` | Delete expired jobs, revisions and segments |
| `migrate` | Apply pending database migrations and exit (`serve` also does this at startup) |

## make

`make help` prints this list.

| Target | Purpose |
|---|---|
| `make setup` | First run: create `.env`, build the images, start the test database |
| `make up`, `make down` | Start and stop everything |
| `make up-tunnel` | `make up` with two Cloudflare quick tunnels: the public site and the console |
| `make url` | Print the URLs of both tunnels |
| `make backend` | Start Postgres, storage and the TTS engine, then apply migrations |
| `make frontend`, `make frontend-tunnel` | Rebuild and restart the app; the second keeps it on the tunnel URLs |
| `make migrate` | Apply pending database migrations |
| `make logs`, `make doctor` | Follow the app log; check the running configuration |
| `make test`, `make test-sidecar` | Go and JS tests; the Python sidecar tests (needs `uv`) |
| `make up-hosted`, `make down-hosted` | HTTPS on your own domains; see [Hosting](hosting.md) |
| `make up-cloudflare`, `make down-cloudflare` | A machine at home behind a Cloudflare Tunnel; see [Hosting](hosting.md) |
| `make blog`, `make blog-down` | The [test blog](../examples/blog/README.md) on its own quick tunnel |
