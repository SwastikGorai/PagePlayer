# Configuration

Every setting is an environment variable. [.env.example](../.env.example) is the file to
copy. A secret can come from a file instead: set `NAME_FILE=/path` in place of `NAME`.

## Addresses

| Variable | Default | Meaning |
|---|---|---|
| `PUBLIC_BASE_URL` | required | The address visitors use, e.g. `https://audio.example.com` |
| `AUDIO_BASE_URL` | `PUBLIC_BASE_URL` + `/audio` | Where audio is served from, for example a CDN |
| `TRUST_PROXY_HEADERS` | `false` | Read the visitor's address from `X-Forwarded-For`, trusting only proxies on loopback and private addresses. Set it only behind a reverse proxy you control |
| `PUBLIC_DOMAIN`, `CONSOLE_DOMAIN` | none | Only for `make up-hosted` and `make up-cloudflare`; see [Hosting](hosting.md) |
| `TUNNEL_TOKEN` | none | Only for `make up-cloudflare`: the token of the Cloudflare Tunnel |
| `SIDECAR_TUNNEL_TOKEN` | none | Only for `make up-sidecar-cloudflare`: the token of the sidecar's Cloudflare Tunnel; see [Hosting](hosting.md) |

## Database and storage

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | required | Postgres. Compose builds it from `POSTGRES_USER`, `POSTGRES_PASSWORD` and `POSTGRES_DB` unless you set it |
| `S3_ENDPOINT` | required | The blob store. Compose points it at Garage |
| `S3_REGION` | `garage` | |
| `S3_BUCKET` | required | |
| `S3_FORCE_PATH_STYLE` | `true` | |
| `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` | none | Keys for an external bucket |
| `S3_CREDENTIALS_FILE` | set by Compose | The key file Garage writes at first start |

To use an external bucket instead of Garage, set `S3_ENDPOINT`, `S3_ACCESS_KEY_ID`,
`S3_SECRET_ACCESS_KEY` and an empty `S3_CREDENTIALS_FILE`.

To use a Postgres hosted elsewhere, set `DATABASE_URL` to its direct address, not a pooled
one: the job queue uses `LISTEN/NOTIFY`, which a transaction-mode pooler drops. The bundled
Postgres container still starts, so `POSTGRES_PASSWORD` must stay set.

## Speech

| Variable | Default | Meaning |
|---|---|---|
| `TTS_ENDPOINTS` | required | Sidecars as `URL\|ENGINE\|CONCURRENCY`, comma-separated. Compose default: `http://tts:8000\|kokoro\|1` |
| `TTS_THREADS` | `4` | CPU threads a sidecar uses |
| `TTS_MAX_CONCURRENCY` | `1` | Requests the Compose sidecar takes at once |
| `PLAYBACK_MODE` | `auto` | `auto`, `progressive` or `background`; see [How it works](how-it-works.md#playback) |

## Fetching and limits

| Variable | Default | Meaning |
|---|---|---|
| `ALLOW_PRIVATE_FETCH` | `false` | Let the worker fetch private addresses. For local testing only |
| `MIN_ARTICLE_WORDS` | `150` | Shorter pages are not read aloud |
| `MAX_NEW_POSTS_PER_SITE_PER_DAY` | `200` | Daily cap for a site with no plan |
| `REVALIDATE_TTL` | `6h` | How long before an article's page is checked again |
| `RETENTION_DAYS` | `30` | Age at which `sweep` deletes old jobs, revisions and segments |
| `QUEUE_POLL_INTERVAL` | `5s` | How often an idle worker looks for jobs |

## Operator and accounts

| Variable | Default | Meaning |
|---|---|---|
| `ADMIN_TOKEN` | none | The bearer token for `/admin/` and the console |
| `SIGNUP_MODE` | `closed` | `closed`, `approval` or `open`; see [Accounts and plans](accounts-and-plans.md) |
| `SESSION_TTL` | `720h` | How long a customer stays signed in |
| `SMTP_URL` | none | `smtp://` uses STARTTLS on port 587 and refuses to send if a non-localhost relay does not offer it; `smtps://` uses TLS on port 465. Required for `SIGNUP_MODE=open` unless `RESEND_API_KEY` is set |
| `RESEND_API_KEY` | none | Sends mail through Resend's HTTPS API instead of SMTP — use this where SMTP ports are blocked, e.g. Railway. Takes precedence over `SMTP_URL` |
| `MAIL_FROM` | none | Required when `SMTP_URL` or `RESEND_API_KEY` is set |
| `TERMS_URL`, `PRIVACY_URL` | none | Shown as links under the signup button |
| `SIGNUP_EMAIL_DOMAINS_BLOCKED` | none | Comma-separated email domains that cannot sign up |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | none | Adds "Continue with Google". Set both, from an OAuth client in Google Cloud Console with the redirect URI `PUBLIC_BASE_URL/v1/auth/google/callback` |
| `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET` | none | Adds "Continue with GitHub". Set both, from a GitHub OAuth App with the callback URL `PUBLIC_BASE_URL/v1/auth/github/callback` |
