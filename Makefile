SHELL := /bin/bash
BIN := grabistack-server
WEB = web

.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo "Grabistack targets:"
	@echo "  help              show this help"
	@echo "  setup             install Go + web dependencies"
	@echo "  db-up             start Postgres (docker compose, :5433)"
	@echo "  db-down           stop Postgres"
	@echo "  db-reset          drop Postgres volume and recreate"
	@echo "  db-shell          psql into the app database"
	@echo "  sqlc              regenerate sqlc query code"
	@echo "  build             build server binary"
	@echo "  run               run the server (auto-applies migrations)"
	@echo "  test              run Go tests"
	@echo "  vet               go vet ./..."
	@echo "  lint              go vet + web lint"
	@echo "  e2e               run a live end-to-end validation (IDEA=\"...\")"
	@echo "  web-dev           start the Next.js dev server"
	@echo "  web-build         production-build the web app"
	@echo "  web-start         serve the production web build"
	@echo "  web-lint          lint the web app"
	@echo "  clean             remove build artifacts"

.PHONY: setup
setup:
	go mod download
	cd $(WEB) && npm install

# ---- Database ----

.PHONY: db-up
db-up:
	docker compose up -d postgres
	@echo "Postgres ready on localhost:5433 (postgres://user:password@localhost:5433/grabistack)"

.PHONY: db-down
db-down:
	docker compose down

.PHONY: db-reset
db-reset:
	docker compose down -v
	docker compose up -d postgres

.PHONY: db-shell
db-shell:
	docker compose exec postgres psql -U user -d grabistack

# ---- Codegen (migrations auto-apply on server boot; see `run`) ----

.PHONY: sqlc
sqlc:
	sqlc generate

# ---- Build & run ----

.PHONY: build
build:
	go build -o $(BIN) ./cmd/server

.PHONY: run
run:
	set -a; . ./.env 2>/dev/null; set +a; go run -race ./cmd/server 2>&1

# ---- Test / quality ----

.PHONY: test
test:
	go test ./...

.PHONY: vet
vet:
	go vet ./...

.PHONY: lint
lint: vet web-lint

.PHONY: e2e
e2e:
	@test -n "$(IDEA)" || (echo "usage: make e2e IDEA=\"your idea\""; exit 1)
	@set -a; . ./.env 2>/dev/null; set +a; go run ./cmd/e2e "$(IDEA)"

# ---- Web ----

.PHONY: web-dev
web-dev:
	cd $(WEB) && npm run dev

.PHONY: web-build
web-build:
	cd $(WEB) && npm run build

.PHONY: web-start
web-start:
	cd $(WEB) && npm start

.PHONY: web-lint
web-lint:
	cd $(WEB) && npm run lint

# ---- Cleanup ----

.PHONY: clean
clean:
	rm -f $(BIN)
	rm -rf $(WEB)/.next