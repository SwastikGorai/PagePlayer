# Website

The project site: the landing page (`/`), the playground (`/demo/`) and the badge spec
(`/badge/`). Plain HTML, CSS and JavaScript modules. There is no build step and no
dependency.

## Run it

Any static file server works, for example:

```sh
python -m http.server 8000 --directory web/site
```

Opening `index.html` from disk does not work, because browsers block module scripts on
`file://`.

## Deploy it

Upload this folder as it is to any static host (GitHub Pages, Cloudflare Pages, an S3
bucket, nginx). All links are relative, so it also works under a sub-path.

`podcastd` also serves this folder at `/`, next to the customer page at `/app/`. The
"Sign in" link in the nav points there, so on a static host it leads nowhere.

## Layout

```
index.html, demo/, badge/   the three pages
assets/tokens.css           design tokens (colours, keyframes); day and night themes
assets/site.css             every component's styles
assets/site.js              theme toggle, nav
assets/ppbadge.js           the badge as drawn in the design (a demo, not the shipped badge)
assets/playground.js        the chunk-cache playground
assets/landing.js           landing page sections and their copy
assets/badge-spec.js        the badge spec page
assets/demo.js              starts the playground page
assets/icons.js             inlined Lucide icons (ISC licence)
assets/audio/               Kokoro recordings used by the landing page
```

Lists of repeated items (pipeline stops, principles, questions) are data arrays at the
top of their section in `assets/landing.js`.

## Audio

`assets/audio/hero.mp3` is the three hero paragraphs read by Kokoro `af_heart`, one request per
paragraph, joined. `assets/audio/hero-timings.json` holds each paragraph's start and end in
seconds and drives the read-along highlight. If the hero text changes, record it again
and update the timings, or delete `hero.mp3` and the page falls back to silent timing.

`assets/audio/chatterbox-sample.mp3` is not recorded yet; its button says so when pressed.

## Tests

```sh
node --test web/site/site.test.mjs
```
