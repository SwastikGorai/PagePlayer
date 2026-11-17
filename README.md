# PagePlayer

PagePlayer is an open-source, self-hosted article-to-podcast service. A site owner
pastes one `<script>` badge into their pages; a visitor clicks it and hears the article
read aloud. The same audio is published as an RSS feed that podcast apps can subscribe to.

Everything runs on one machine, CPU only.

## How it works

1. The badge sends `{site_key, url}` to the server. It never sends page text.
2. If the article already has audio, the server answers with its address. Otherwise it
   queues a job and the badge polls until audio is ready.
3. The worker fetches the page (registered domains only, never private addresses),
   extracts the article, splits it into chunks, synthesizes the chunks it has not cached,
   and stitches one MP3. Editing a paragraph re-synthesizes only that paragraph.
4. Segments are playable as soon as they are stored, so audio starts before the whole
   article is done.

More in [docs/how-it-works.md](docs/how-it-works.md).

## Main parts

| Part | Role |
|---|---|
| Badge (`web/badge`) | The script on the site owner's pages. Asks for audio and plays it |
| `podcastd` (`cmd`, `internal`) | One Go process: the API, the worker, the web pages |
| Postgres | The only datastore, and the job queue |
| Blob store | Holds the audio. Garage by default; any S3-compatible store works |
| TTS sidecar (`sidecar`) | A Python server that turns text into speech. Kokoro by default, Chatterbox optional |
| Dashboard (`/app/`) and console (`/console/`) | For customers who sign up, and for the operator who hosts it |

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

The feed is at `/feed/blog.xml`.

## Documentation

| Page | What it covers |
|---|---|
| [How it works](docs/how-it-works.md) | The path from a click to audio: the queue, the worker, caching, playback, the feed |
| [API](docs/api.md) | Every route, who may call it, and on which port |
| [Configuration](docs/configuration.md) | Every environment variable and its default |
| [Commands](docs/commands.md) | The `podcastd` commands and the `make` targets |
| [Accounts and plans](docs/accounts-and-plans.md) | Running it for other people: signups, plans, the console, domain checks, mail |
| [Hosting](docs/hosting.md) | Your own domains with HTTPS, a machine at home through a Cloudflare Tunnel, backups, quick tunnels for testing |
| [Development](docs/development.md) | Code layout, tests, migrations |
| [The badge](web/badge/README.md) | Attributes, styling, Content-Security-Policy |
| [The TTS sidecar](sidecar/README.md) | Engines, weights, its HTTP interface |

## License

Apache-2.0 — see [LICENSE](LICENSE).
