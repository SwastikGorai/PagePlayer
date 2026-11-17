# Badge

`badge.js` is the embeddable player: one dependency-free script, about 6 KB gzipped
(CI fails above 25 KB). The server embeds it and serves it at `/badge.js`.

## Embed

```html
<script async src="https://audio.example.com/badge.js" data-site-key="pk_..."></script>
```

| Attribute | Meaning |
|---|---|
| `data-site-key` | The site's public key (required). |
| `data-target` | CSS selector of the element to mount in. Default: where the script tag is, or the top of `<article>`/`<main>` when the tag is in `<head>`. |
| `data-label` | Text next to the play button. Default: "Listen". |
| `data-api` | API base URL. Default: the origin the script was loaded from. |
| `data-theme` | `light` or `dark`. Default: chosen from the page's text colour. |
| `data-lookup` | `off` stops the request on page load; the length and the voice then appear after the first click. |

The badge sends the page's `<link rel="canonical">` URL, or the address without its
fragment. It never sends page text. When the page loads the badge asks `GET /v1/lookup` once, with the site key and that URL, for
the length of the audio and the voice. That request only reads: it makes no audio and stores
nothing. Audio is made and played only after a click.

The page's host must be one of the site's registered domains, or the API answers 403.

## Styling

The player is a pill (`div.pageplayer`) with a round play button, a status line, the
elapsed and remaining time, a waveform that marks how far the article has played, and
the voice. It has its own fill, border and system font, in a light and a dark set of
colours. It picks the dark set when the text around it is light; `data-theme` overrides
that. The waveform shows the parts that are made, the part that has played and the
playhead. The play button and the playhead use `--pageplayer-accent` (default `#E8462A`);
set it on any ancestor to match your brand:

```css
.pageplayer { --pageplayer-accent: #2a6ae8; }
```

The state is exposed as `data-state` (`idle`, `preparing`, `waiting`, `playing`,
`paused`, `buffering`, `blocked`, `error`) for CSS. Left and right arrow keys on the play
button skip 10 seconds once the finished file is playing. The length is shown before the
first click when the article already has audio. The focus ring shows for keyboard focus.

## Content-Security-Policy

With `https://audio.example.com` as the PagePlayer host:

```
script-src  https://audio.example.com
connect-src https://audio.example.com
media-src   https://audio.example.com blob:
```

`blob:` is for the short silent clip the badge plays on the click, which keeps later
playback allowed on browsers that require a user gesture. If `AUDIO_BASE_URL` points at
a CDN or bucket, add that host to `media-src`. The badge sets styles through the DOM, so
`style-src` needs no `unsafe-inline`.

## Playback

- **Progressive** (Kokoro by default): segments play in order as they are stored, with
  the next one preloaded in a second audio element; at a segment boundary the player
  moves to the finished file at the matching offset.
- **Background** (slower engines): the badge says the audio is being prepared and offers
  it once the finished file exists.

While nothing is playable the badge polls once a second; after the first segment it
backs off to five seconds.

## Tests

```
node --test web/badge/badge.test.mjs
go test ./web/badge
```

## Verifying a domain

On an instance where site owners sign up themselves, a domain must be verified before the
badge works on it. Put the badge tag in the HTML of one page on the domain, then press
"Check my page" in the dashboard and give that page's address. The server fetches the page
without running scripts, so a badge that a tag manager injects is not seen: for the check,
place the tag directly in the HTML of one page.
