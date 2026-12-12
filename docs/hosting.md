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

## On a machine at home, through a Cloudflare Tunnel

Use this when the machine has no public address, for example a spare laptop. The tunnel
connects out to Cloudflare, so you open no ports on your router, and Cloudflare serves
HTTPS. You need a domain whose DNS is on Cloudflare.

1. In the Cloudflare dashboard, open Zero Trust, then Networks, then Tunnels. Create a
   tunnel of the type "Cloudflared" and copy its token.
2. In the tunnel's "Public Hostname" tab, add a hostname, for example
   `pageplayer.example.com`, with the service `http://app:8080`.
3. Set these in `.env`:

   ```
   POSTGRES_PASSWORD=<a long random value>
   PUBLIC_DOMAIN=pageplayer.example.com
   TUNNEL_TOKEN=<the token from step 1>
   ADMIN_TOKEN=<openssl rand -hex 32>
   SIGNUP_MODE=approval
   ```

4. Start it:

   ```sh
   make up-cloudflare
   ```

The public site is on `https://pageplayer.example.com`. Both ports are published on
`127.0.0.1` only, so nothing is reachable from your home network except through the
tunnel. The console is at `http://localhost:8081/console/` on the machine itself.

To reach the console from elsewhere, add a second public hostname with the service
`http://app:8081` and put a Cloudflare Access policy on it, so only you can open it.
Without that policy `ADMIN_TOKEN` is its only guard.

The overlay sets `PUBLIC_BASE_URL` and `TRUST_PROXY_HEADERS`; leave both out of `.env`.
The containers start again after a reboot when Docker starts at login. Turn off sleep on
the machine: while it sleeps, the badge and the feeds are down for every site.
`make down-cloudflare` stops the stack and keeps the data.

## The app in the cloud, the sidecar at home

Use this split when the app runs on a host you don't control (Railway and the
like) and synthesis should run on your own machine. Only the sidecar and its
tunnel run locally; the sidecar publishes no port, the tunnel reaches it on the
Compose network.

1. In the Cloudflare dashboard, open Zero Trust, then Networks, then Tunnels.
   Create a second tunnel (separate from the one above, if you use it) and copy
   its token.
2. In that tunnel's "Public Hostname" tab, add a hostname, for example
   `tts.example.com`, with the service `http://tts:8000`.
3. Set this in `.env`:

   ```
   SIDECAR_TUNNEL_TOKEN=<the token from step 1>
   ```

4. Start it:

   ```sh
   make up-sidecar-cloudflare
   ```

5. In the cloud app's environment, set:

   ```
   TTS_ENDPOINTS=https://tts.example.com|kokoro|1
   ```

The hostname is public and the sidecar has no authentication: anyone who has it
can synthesize on your machine, so make the hostname unguessable, a long random
subdomain. Kokoro works through the tunnel; Chatterbox does not, because
Cloudflare cuts a response that sends no bytes for about 100 s. The sidecar
restarts after a reboot; while the machine sleeps, no audio is generated.
`make down-sidecar-cloudflare` stops the sidecar and keeps the data.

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
