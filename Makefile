export TEST_DATABASE_URL ?= postgres://postgres:test@127.0.0.1:54329/postgres?sslmode=disable

COMPOSE := docker compose
METRICS := http://127.0.0.1:20241
tunnel-url = https://$(patsubst {"hostname":"%"},%,$(shell curl -s $(METRICS)/quicktunnel))

ifdef TUNNEL
up frontend: tunnel
up frontend: private export PUBLIC_BASE_URL = $(tunnel-url)
up frontend: private export TRUST_PROXY_HEADERS = true
endif

.PHONY: help setup backend migrate frontend up down logs doctor url tunnel test test-db test-go test-web test-sidecar

help:
	@echo make setup            first run: create .env, build the images, start the test database
	@echo make up               start everything
	@echo make up TUNNEL=1      the same, reachable from other devices through a Cloudflare quick tunnel
	@echo make backend          start Postgres, storage and the TTS engine, then apply migrations
	@echo make migrate          apply pending database migrations
	@echo make frontend         rebuild and restart the app: API, /app/, the badge, and the console on port 8081
	@echo make url              print the tunnel's public URL
	@echo make down             stop everything, the tunnel included
	@echo make logs             follow the app log
	@echo make doctor           check the running configuration
	@echo make test             Go and JS test suites
	@echo make test-sidecar     Python TTS server tests, needs uv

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
	$(if $(TUNNEL),@echo Public URL: $(tunnel-url))

up: .env
	$(COMPOSE) up -d --build
	$(if $(TUNNEL),@echo Public URL: $(tunnel-url))

tunnel:
	$(COMPOSE) --profile tunnel up -d tunnel
	curl -sf --retry 30 --retry-delay 1 --retry-all-errors $(METRICS)/ready

url:
	@echo $(tunnel-url)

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
	node --test web/badge/badge.test.mjs web/site/site.test.mjs web/shared/ui.test.mjs

test: test-go test-web

test-sidecar:
	cd sidecar && uv sync --frozen && uv run pytest -q
