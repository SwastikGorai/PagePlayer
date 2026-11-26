<p align="center">
  <img src="docs/images/banner.png" width="100%" alt="PagePlayer: every article you publish is already a podcast episode">
</p>

<p align="center">
  <a href="https://pageplayer.isgoated.fyi"><img src="https://img.shields.io/badge/website-pageplayer.isgoated.fyi-E8462A?style=for-the-badge&labelColor=1B1A17" alt="Website"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-F4EFE6?style=for-the-badge&labelColor=1B1A17" alt="License: Apache-2.0"></a>
</p>

<p align="center">
  <a href="https://pageplayer.isgoated.fyi"><b>Website</b></a> &nbsp;·&nbsp;
  <a href="#quick-start"><b>Quick start</b></a> &nbsp;·&nbsp;
  <a href="#how-it-works"><b>How it works</b></a> &nbsp;·&nbsp;
  <a href="#documentation"><b>Docs</b></a> &nbsp;·&nbsp;
  <a href="web/badge/README.md"><b>The badge</b></a>
</p>

<hr>

<p align="center">
  <img src="docs/images/landing.png" width="900" alt="The PagePlayer landing page with the listen button under the headline">
</p>

<p align="center"><i>Add one line to your site. Readers press play, podcast apps subscribe, and you never record a thing.</i></p>

<br>

<table>
<tr>
<td align="center" width="25%"><b>Listen button</b><br><sub>One script tag. Playback starts while the rest is still being made.</sub></td>
<td align="center" width="25%"><b>Podcast feed</b><br><sub>Your archive becomes a show in any podcast app.</sub></td>
<td align="center" width="25%"><b>Instant updates</b><br><sub>Edit a post and only the changed paragraphs are read again.</sub></td>
<td align="center" width="25%"><b>Yours to run</b><br><sub>One machine, CPU only. No outside AI, no telemetry.</sub></td>
</tr>
</table>

## The badge

<p align="center">
  <img src="docs/images/badge.png" width="560" alt="The PagePlayer listen badge in light and dark themes">
  <br><sub>One pill on every article. Follows the page's light or dark theme, works from the keyboard.</sub>
</p>

```html
<script async src="https://your-host/badge.js" data-site-key="pk_..."></script>
```

## Cloud or self-hosted

| | Cloud | Self-hosted |
|---|:---:|:---:|
| Setup | Sign up, paste one line | `docker compose up` |
| Servers to run | None | One machine, CPU only |
| Your articles go to | Your PagePlayer host, public pages only | Nowhere, stays on your server |

## See it work

<p align="center">
  <img src="docs/images/playground.png" width="900" alt="The playground: edit a paragraph and see which chunks are re-synthesized">
  <br><sub>The playground: edit a paragraph and watch only that part regenerate.</sub>
</p>

```mermaid
flowchart LR
    R(["Reader presses play"]) --> Q{"Is the audio<br>already made?"}
    Q -- "Yes" --> P(["Plays right away"])
    Q -- "No" --> F["Read the article<br>from your site"]
    F --> V["Voice only the new<br>paragraphs"]
    V --> S[("Save the audio")]
    S --> P
    S --> D(["Add to the podcast feed"])

    classDef start fill:#E8462A,stroke:#B3321B,color:#FFF8F0
    classDef step fill:#F4EFE6,stroke:#1B1A17,color:#1B1A17
    classDef done fill:#1B1A17,stroke:#1B1A17,color:#FFF8F0
    class R start
    class Q,F,V,S step
    class P,D done
```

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

## Core parts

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

## Credits

PagePlayer stands on the shoulders of two excellent open-source speech models. Huge thanks to the people who build and share them.

| Project | Used for | Links |
|---|---|---|
| **Kokoro** by hexgrad | The default voice engine | [GitHub](https://github.com/hexgrad/kokoro) · [Model](https://huggingface.co/hexgrad/Kokoro-82M) |
| **Chatterbox** by Resemble AI | The optional expressive engine | [GitHub](https://github.com/resemble-ai/chatterbox) |

PagePlayer is not affiliated with either project.

## License

Apache-2.0. See [LICENSE](LICENSE).
