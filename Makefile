export TEST_DATABASE_URL ?= postgres://postgres:test@127.0.0.1:54329/postgres?sslmode=disable

COMPOSE := docker compose
quick-url = https://$(patsubst {"hostname":"%"},%,$(shell curl -s http://127.0.0.1:$(1)/quicktunnel))
tunnel-url = $(call quick-url,20244)
console-url = $(call quick-url,20242)

.PHONY: help setup backend migrate frontend frontend-tunnel up up-tunnel down logs doctor url tunnel test test-db test-go test-web test-sidecar blog blog-url blog-down up-hosted down-hosted up-cloudflare down-cloudflare up-sidecar-cloudflare down-sidecar-cloudflare

BLOG := $(COMPOSE) -f examples/blog/compose.yml --env-file .env

help:
	@echo make setup                    first run: create .env, build the images, start the test database
	@echo make up                       start everything
	@echo make up-tunnel                the same, with two Cloudflare quick tunnels: the public site and the console
	@echo make backend                  start Postgres, storage and the TTS engine, then apply migrations
	@echo make migrate                  apply pending database migrations
	@echo make frontend                 rebuild and restart the app: API, /app/, the badge, and the console on port 8081
	@echo make frontend-tunnel          the same, keeping the app on the tunnel URLs
	@echo make url                      print the URLs of both tunnels: the public site and the console
	@echo make down                     stop everything, the tunnel included
	@echo make logs                     follow the app log
	@echo make doctor                   check the running configuration
	@echo make test                     Go and JS test suites
	@echo make test-sidecar             Python TTS server tests, needs uv
	@echo make up-hosted                production: HTTPS on PUBLIC_DOMAIN and CONSOLE_DOMAIN from .env
	@echo make down-hosted              stop the production stack
	@echo make up-cloudflare            a machine at home: PUBLIC_DOMAIN through a Cloudflare Tunnel, TUNNEL_TOKEN from .env
	@echo make down-cloudflare          stop that stack
	@echo make up-sidecar-cloudflare    only the TTS sidecar at home, behind its own Cloudflare Tunnel (SIDECAR_TUNNEL_TOKEN)
	@echo make down-sidecar-cloudflare  stop that sidecar
	@echo make blog                     a test blog with the badge on its own quick tunnel, after make up-tunnel
	@echo make blog-down                stop the test blog

.env:
	git show HEAD:.env.example > .env
	@echo Created .env. Set POSTGRES_PASSWORD and ADMIN_TOKEN in it, then run: make up

setup: .env test-db
	$(COMPOSE) build

backend: .env
	$(COMPOSE) up -d postgres garage-init tts
	$(COMPOSE) run --rm --build app migrate

migrate:
	$(COMPOSE) run --rm --build app migrate

frontend: .env
	$(COMPOSE) up -d --build app

up: .env
	$(COMPOSE) up -d --build

up-tunnel frontend-tunnel: private export PUBLIC_BASE_URL = $(tunnel-url)
up-tunnel frontend-tunnel: private export TRUST_PROXY_HEADERS = true

up-tunnel: .env tunnel
	$(COMPOSE) up -d --build
	@$(MAKE) -s url

frontend-tunnel: .env tunnel
	$(COMPOSE) up -d --build app
	@$(MAKE) -s url

tunnel:
	$(COMPOSE) --profile tunnel up -d tunnel tunnel-console
	curl -sf --retry 30 --retry-delay 1 --retry-all-errors http://127.0.0.1:20244/ready http://127.0.0.1:20242/ready

url:
	@echo Public URL:  $(tunnel-url)
	@echo Console URL: $(console-url)/console/

down:
	$(COMPOSE) --profile tunnel down

logs:
	$(COMPOSE) logs -f app

doctor:
	$(COMPOSE) run --rm app doctor

test-db:
	docker start pp-test-pg || docker run -d --name pp-test-pg -e POSTGRES_PASSWORD=test -p 54329:5432 postgres:17.6-bookworm

test-go: test-db
	go vet ./...
	go test ./...

test-web:
	node --test web/badge/badge.test.mjs web/site/site.test.mjs web/shared/ui.test.mjs web/shared/settings.test.mjs web/shared/selector.test.mjs web/shared/billing.test.mjs

test: test-go test-web

test-sidecar:
	cd sidecar && uv sync --frozen && uv run pytest -q

blog: private export PAGEPLAYER_URL = $(filter-out https://,$(tunnel-url))
blog: .env
	$(if $(PAGEPLAYER_URL),,$(error make blog: no public app URL. Run make up-tunnel first, or pass one: make blog PAGEPLAYER_URL=https://your-app.example.com))
	$(BLOG) up -d
	curl -sf --retry 30 --retry-delay 1 --retry-all-errors http://127.0.0.1:20243/ready
	@$(MAKE) -s blog-url

blog-url:
	@echo Blog URL: $(call quick-url,20243)

up-hosted down-hosted: COMPOSE += -f docker-compose.yml -f deploy/hosted/compose.yml

up-hosted: .env
	$(COMPOSE) up -d --build

down-hosted:
	$(COMPOSE) down

up-cloudflare down-cloudflare: COMPOSE += -f docker-compose.yml -f deploy/tunnel/compose.yml

up-cloudflare: .env
	$(COMPOSE) up -d --build

down-cloudflare:
	$(COMPOSE) down

up-sidecar-cloudflare: .env
	$(COMPOSE) --profile sidecar-tunnel up -d tunnel-tts
	@echo Point TTS_ENDPOINTS in the cloud app at the tunnel's public hostname.

down-sidecar-cloudflare:
	$(COMPOSE) --profile sidecar-tunnel down

blog-down:
	$(BLOG) down
