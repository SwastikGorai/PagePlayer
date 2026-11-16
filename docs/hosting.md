# Hosting

## On your own domains, with HTTPS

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
nowhere else.

The console's login is open to the internet and `ADMIN_TOKEN` is its only guard, so make
the token long and random.

The overlay sets `PUBLIC_BASE_URL` from `PUBLIC_DOMAIN` and turns on
`TRUST_PROXY_HEADERS`; leave both out of `.env`. Session cookies are marked `Secure`
because the address is `https://`.

For `SIGNUP_MODE=open`, also set `SMTP_URL` and `MAIL_FROM`; see
[Accounts and plans](accounts-and-plans.md). `make down-hosted` stops the stack and keeps
the data.

## Behind your own reverse proxy

Run the plain stack (`make up`) and point the proxy at port 8080. Set `PUBLIC_BASE_URL`
to the public address and `TRUST_PROXY_HEADERS=true`, so per-IP rate limits see the
visitor's address. Do not send public traffic to port 8081.

## Backups

Everything that must survive is in two places:

- the Postgres database: `docker compose exec postgres pg_dump -U pageplayer pageplayer`
- the audio files, in the `garage-data` and `garage-meta` volumes

Audio can be generated again from the articles. Accounts, sites and plans cannot, so back
up the database.

## Quick tunnels, for testing

`make up-tunnel` starts the stack with two Cloudflare quick tunnels, one to the public
site and one to the console, and prints both URLs (`make url` prints them again). Use it
to try the service from other devices.

Anyone with the console's tunnel URL reaches the console's login, so `ADMIN_TOKEN` is
then the only thing guarding it. Quick tunnel URLs change on every start.

The [test blog](../examples/blog/README.md) (`make blog`) gives you pages with the badge
on a public address, so the server can fetch them.
