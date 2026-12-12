# How it works

## The parts

| Part | Role |
|---|---|
| Badge (`web/badge`) | The script on the site owner's pages. Asks for audio and plays it |
| `podcastd` (Go) | One process that runs the API and the worker |
| Postgres | The only datastore, and the job queue |
| Blob store | Holds the audio. Garage by default; any S3-compatible store works |
| TTS sidecar (`sidecar`) | A Python server that turns text into speech. Kokoro by default, Chatterbox optional |

`podcastd` listens on two ports. Port 8080 is the public one: the landing page, the badge,
the API the badge calls, the customer dashboard, audio and feeds. Port 8081 has the
operator console and everything under `/admin/`; port 8080 answers 404 for those.

## From a click to audio

1. When the page loads, the badge asks `GET /v1/lookup` for the length of the audio and
   the voice. This only reads; it never starts work.
2. On a click, the badge sends `{site_key, url}` to `POST /v1/resolve`. It never sends
   page text. The page's host must be one of the site's registered domains.
3. If the article already has audio, the answer is `ready` with an `audio_url`.
   Otherwise a job is queued and the answer is `preparing` with a `job_id`, which the
   badge polls at `GET /v1/jobs/{id}`. Visitors who arrive at the same time share one job.
4. The worker claims the job and fetches the page. It fetches only from the site's
   registered domains and never from private, loopback or metadata addresses; this is
   checked again on every redirect.
5. It extracts the article, follows `rel=canonical`, and refuses pages shorter than
   `MIN_ARTICLE_WORDS`.
6. It turns the article into plain text the same way every time and splits it into
   chunks by paragraph.
7. It sends each chunk it has not made before to the sidecar, encodes the result as MP3,
   and stores it. When all chunks are done it joins them into one MP3 for that revision
   of the article.

## Caching

Each chunk is stored under a hash of its text and the voice. An unchanged article costs
no speech synthesis the second time, and editing one paragraph makes only that paragraph
again.

A stored article is checked against its page again after `REVALIDATE_TTL` (default 6
hours). Until the new audio is ready, visitors get the old audio and the answer is marked
`stale`. Changing a site's voice, engine, speed or selectors marks its posts dirty, and
the next visit regenerates the changed rendering instead of serving the old one. A site
can also ask for a check at once with `POST /v1/sites/{id}/revalidate`, signed with the
site secret, for example from a publish hook: the pending check then fetches the page
anew and re-synthesizes only the paragraphs that changed.

## Playback

There are two modes, chosen by `PLAYBACK_MODE`:

- `progressive`: each segment is playable as soon as it is stored, so audio starts before
  the whole article is done. The badge plays segments in order, then the final file.
- `background`: the whole file is made first. The badge says the audio will be ready in a
  few minutes and offers it when it is.

`auto`, the default, uses `progressive` for Kokoro and `background` for other engines.

## The queue

Jobs are rows in Postgres. A worker claims one in a short transaction and then holds a
lease on it; if the worker dies, the lease runs out and the job is claimed again.

Jobs have a priority: a visitor's click first, then revalidation, then pre-warming a site
from its sitemap. Inside one priority, accounts take turns, so one account with many
articles does not hold up the others.

## Speech engines

`TTS_ENDPOINTS` lists the sidecars as `URL|ENGINE|CONCURRENCY`, separated by commas. The
worker sends each chunk to the least busy sidecar that runs the site's engine. A sidecar
that answers 503 with `Retry-After` is busy, not broken, and the worker waits.

## The feed

Each site has a podcast feed at `/feed/{slug}.xml`: RSS 2.0 with iTunes tags, exact
enclosure lengths, durations and stable GUIDs. Audio URLs under `/audio/` never change
once published and are served with Range support and immutable cache headers.

## Limits and clean-up

- Each site has a cap on new posts per day (`MAX_NEW_POSTS_PER_SITE_PER_DAY`, or the
  account's plan). See [Accounts and plans](accounts-and-plans.md).
- The public API is rate-limited per IP address and per site key.
- `sweep` deletes jobs, revisions and segments older than `RETENTION_DAYS`.
