# Accounts and plans

This page is for running PagePlayer for other people. If you only use it for your own
sites, make them through `/admin/sites` (see [API](api.md)) and skip this page: those
sites belong to no account and have no plan.

## Signups

`SIGNUP_MODE` decides who can sign up.

| Mode | What happens |
|---|---|
| `closed` (default) | Nobody can sign up |
| `approval` | A new account can log in but cannot add a site until you activate it |
| `open` | A new account can add a site as soon as its email address is confirmed. Needs `SMTP_URL` or `RESEND_API_KEY`; the server refuses to start without one |

The landing page at `/` has "Sign up" and "Sign in" links to `/app/`. Customers use
`/app/`. They see only their own sites and cannot set quotas.

### Google and GitHub sign-in

Set `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, or `GITHUB_CLIENT_ID` and
`GITHUB_CLIENT_SECRET`, and `/app/` shows "Continue with Google" or "Continue with GitHub".
The provider must vouch for the email address: Google's verified flag, or GitHub's primary
verified address. An unverified address is refused.

| Case | What happens |
|---|---|
| New address | An account is made with the address already confirmed, then signed in. `SIGNUP_MODE` still applies: `approval` makes it pending, `closed` refuses it |
| Address of a confirmed account | The provider is linked to that account and it signs in |
| Address of an unconfirmed account | The provider is linked, the address is confirmed, and the account's password and sessions are removed, because whoever set them never proved the address |
| A provider identity seen before | Signs in to its linked account, even if the provider's address has changed since |

An account made this way has no password. Its owner can set one on the Account page.

## Plans

Every account has a plan. A plan caps:

- the number of sites
- the characters synthesized per calendar month, across the account's sites
- the new posts per day per site
- the TTS engines the account may use

`0` means no cap, and an empty engine list means every engine. A new account gets the
default plan. The first start creates one called `free`: 1 site, 200,000 characters a
month, 20 new posts a day, Kokoro only.

When several accounts have jobs waiting, the queue serves them in turn. The console's
account list and each customer's dashboard show how much audio the account stores.

## The console

The console is at `http://localhost:8081/console/`. It asks for `ADMIN_TOKEN` and keeps it
for the browser tab only. There you change plans, add plans, approve, suspend and delete
accounts, and see sites, the queue and health. The same actions are in the API under
`/admin/`; see [API](api.md#examples).

The console and everything under `/admin/` are served on port 8081 only. Port 8080, the
one you put on the internet, answers 404 for them. Compose publishes 8081 on `127.0.0.1`,
so it is reachable from the server itself. To use it from elsewhere:

- forward the port over SSH: `ssh -L 8081:127.0.0.1:8081 server`
- or put it behind a VPN
- or give it its own domain; see [Hosting](hosting.md)

## Domain checks

A customer's domain starts unverified, and the server fetches nothing from it. To verify,
the customer puts the badge on a page of that domain and presses "Check my page" in
`/app/` (`POST /v1/me/sites/{id}/verify-domain`). The server fetches that page and looks
for the badge tag with the site's key. One domain can be verified for one site only.
Sites made through `/admin/sites` skip this.

## Mail

Set `SMTP_URL` — or `RESEND_API_KEY`, which sends through Resend's HTTPS API where SMTP ports are blocked — and `MAIL_FROM` to send mail. With mail on:

- a new account gets a link to confirm its address and cannot add a site before opening it
- "Forgot your password?" on the login page mails a reset link
- signing up with an address that already has an account answers the same as a new one
  and mails the owner instead

`approval` works without mail: the console's "Reset link" button on an account gives you
a link to pass on by hand.

`SIGNUP_EMAIL_DOMAINS_BLOCKED` refuses sign-ups from the listed email domains.
`TERMS_URL` and `PRIVACY_URL` add links under the signup button.

## Rate limits

Signup, login, provider sign-in and reset are rate-limited per IP address. Behind a reverse proxy every
visitor has the proxy's address, so set `TRUST_PROXY_HEADERS=true` there or one busy
visitor locks everyone out.

## Deleting

Deleting a site (`DELETE /v1/me/sites/{id}` or `DELETE /admin/sites/{id}`) removes its
audio files, posts, jobs and feed. Deleting an account deletes its sites the same way.
The characters an account used this month are kept when a site is deleted.
