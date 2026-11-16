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
"Sign in" and "Sign up" links point there. A static host has no `/app/`, so there they
lead to the 404 page.

On Cloudflare Pages or Netlify, set the build command to `sh deploy/pages/build.sh`, the
output directory to `web/site`, and the environment variable `PUBLIC_BASE_URL` to the
address of the running service, for example `https://audio.example.com`. The script
writes a `_redirects` file that sends `/app/` there. On another host, add that redirect
yourself.

`404.html` is the page for an unknown address. Cloudflare Pages and GitHub Pages serve it
by themselves, and `podcastd` serves it to browsers. It loads its files from `/assets/`,
so it needs the site at the root of the host.

## Layout

```
index.html, demo/, badge/   the three pages
404.html                    the page for an unknown address
assets/tokens.css           design tokens (colours, keyframes); day and night themes
assets/site.css             every component's styles
assets/site.js              theme toggle, nav
assets/ppbadge.js           a drawing of the badge for these pages; the real one is web/badge/badge.js
assets/playground.js        the chunk-cache playground
assets/landing.js           landing page sections and their copy
assets/badge-spec.js        the badge spec page
assets/demo.js              starts the playground page
assets/notfound.js          the 404 page's path line and waveform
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

## Tests

```sh
node --test web/site/site.test.mjs
```
