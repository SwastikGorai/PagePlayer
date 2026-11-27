# API

The full description is served at `/openapi.yaml`
([source](../internal/api/openapi.yaml)).

## Port 8080, public

| Route | Purpose |
|---|---|
| `POST /v1/resolve` | Ask for an article's audio: `ready`, `ready` + `stale`, `preparing`, `failed` or `quota_exceeded` |
| `GET /v1/jobs/{id}` | Poll a job; lists the segments that are ready |
| `GET /v1/lookup` | Read-only: the length of an article's audio, if it exists, and the site's voice. The badge calls it on page load |
| `POST /v1/sites/{id}/revalidate` | Publish hook, authenticated with the site secret |
| `GET /audio/*` | Audio with Range support and immutable cache headers |
| `GET /feed/{slug}.xml` | Podcast RSS feed |
| `GET /badge.js` | The badge |
| `GET /v1/plans` | The public plans and the signup mode |
| `/v1/auth/...` | Signup, login, logout, email confirmation, password reset |
| `GET /v1/auth/{google,github}/start`, `/callback` | One-click sign-in; enabled per provider by its client ID and secret |
| `/v1/me...` | The signed-in customer's account and sites (session cookie) |
| `POST /v1/me/sites/{id}/preview` | Run the real extractor on one page of the site: what would be read, why it would be rejected, and what each candidate selector matches |
| `GET /v1/me/sites/{id}/preview/document` | The page as the server fetches it, sanitized for a sandboxed preview iframe |
| `GET /app/` | The customer dashboard: sign up, log in, sites, usage, account |
| `GET /` | The landing page, playground and badge spec |
| `GET /healthz` | Liveness: `{"status":"ok"}` only; the dependency report is on port 8081 |

The badge's three routes (`resolve`, `jobs`, `lookup`) answer only when the request's
`Origin` is one of the site's registered domains.

## Port 8081, operator

Everything under `/admin/` needs `Authorization: Bearer $ADMIN_TOKEN`.

| Route | Purpose |
|---|---|
| `/admin/sites...` | Sites, keys, quotas, feed settings, jobs, posts, revisions and the extraction preview |
| `/admin/plans...` | Plans |
| `/admin/accounts...` | Approve, suspend, re-plan and delete accounts; make a password reset link |
| `GET /admin/overview`, `GET /admin/engines` | Queue and health figures; the engines and voices |
| `GET /console/` | The operator console. It asks for `ADMIN_TOKEN` and keeps it for the browser tab only |

## Examples

Create a site that belongs to no account (the response shows the site secret once):

```sh
curl -X POST http://localhost:8081/admin/sites \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"slug":"blog","name":"My Blog","domains":["blog.example.com"]}'
```

Plans and accounts:

```sh
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://localhost:8081/admin/plans
curl -X PATCH http://localhost:8081/admin/plans/$PLAN_ID \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"chars_per_month":1000000,"max_sites":3}'
curl -H "Authorization: Bearer $ADMIN_TOKEN" "http://localhost:8081/admin/accounts?status=pending"
curl -X PATCH http://localhost:8081/admin/accounts/$ACCOUNT_ID \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"status":"active"}'
```
