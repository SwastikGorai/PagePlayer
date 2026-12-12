# Commands

## podcastd

`podcastd` is the single binary behind the app image. In Compose, run a
command from the repository root as `docker compose run --rm app <command>`,
with the stack up (`make up` or `make backend`).

### Daily

| Command | Purpose |
|---|---|
| `serve` | The API and the worker (the default) |
| `migrate` | Apply pending database migrations and exit. `serve` also does this at startup |
| `doctor` | Check the database, blob store, ffmpeg and the TTS endpoints. Run it first when the stack behaves oddly |
| `healthcheck` | Exit 0 when a local server answers `GET /healthz`, 1 otherwise |

### One article

| Command | Purpose |
|---|---|
| `extract URL` | Print the article text the worker would read |
| `synth article.txt` | Turn a text file into one MP3 |
| `enqueue --site SLUG URL` | Queue a job for the article |
| `status JOB_ID` | Inspect a queued job |
| `prewarm --site SLUG` | Crawl the site's sitemap and queue low-priority jobs |
| `sweep` | Delete expired jobs, revisions and segments |

### Measuring the sidecar

`benchmark` measures a running sidecar: real-time factor, time to the first
segment, peak memory, and the playback mode those numbers support. The
endpoint defaults to the first `TTS_ENDPOINTS` entry; `--cores` is the number
of cores on the sidecar's machine. The bar for progressive playback is a first
segment within 3 s and an RTF below 0.7; above that the recommendation is
`background` mode.

```sh
docker compose run --rm app benchmark --endpoint http://tts:8000 --cores 4
```

## make

`make help` prints the targets, one line each. They all start the same stack;
the difference is what sits in front of it, and where. See
[Hosting](hosting.md) for the full story.

| You want | Run |
|---|---|
| Develop on your machine | `make up` |
| Try it from other devices | `make up-tunnel` (the URLs change on every restart) |
| Serve real traffic on your own server | `make up-hosted` |
| Serve real traffic from a machine at home | `make up-cloudflare` |
| Keep the app in the cloud, the sidecar at home | `make up-sidecar-cloudflare` |

### Everyday

| Target | Purpose |
|---|---|
| `make setup` | First run: create `.env`, build the images, start the test database |
| `make up`, `make down` | Start and stop everything |
| `make backend` | Start Postgres, storage and the TTS engine, then apply migrations |
| `make frontend` | Rebuild and restart just the app: the API, `/app/`, the badge, the console |
| `make frontend-tunnel` | The same, but keep the app on the quick-tunnel URLs |
| `make migrate` | Apply pending database migrations |
| `make logs` | Follow the app log |
| `make doctor` | Check the running configuration |

### On the internet

Every mode has a way down: `make down` stops the whole project, quick tunnels
included; the others pair with `down-hosted`, `down-cloudflare` and
`down-sidecar-cloudflare`, which stop that stack and keep the data.

| Target | Purpose |
|---|---|
| `make up-tunnel` | Two Cloudflare quick tunnels, one to the public site and one to the console. For testing from other devices, not production |
| `make url` | Print the URLs of both quick tunnels |
| `make up-hosted`, `make down-hosted` | Caddy with HTTPS on your own domains; see [Hosting](hosting.md) |
| `make up-cloudflare`, `make down-cloudflare` | The whole stack at home behind a Cloudflare Tunnel, with `TUNNEL_TOKEN`; see [Hosting](hosting.md) |
| `make up-sidecar-cloudflare`, `make down-sidecar-cloudflare` | Only the TTS sidecar at home, behind its own tunnel (`SIDECAR_TUNNEL_TOKEN`), for an app hosted in the cloud; see [Hosting](hosting.md) |
| `make blog`, `make blog-down` | The [test blog](../examples/blog/README.md) on its own quick tunnel; needs the app on a public URL first (`make up-tunnel`, or pass `PAGEPLAYER_URL=…`) |

### Tests

| Target | Purpose |
|---|---|
| `make test` | The Go and JS test suites |
| `make test-sidecar` | The Python sidecar tests; needs `uv` |
