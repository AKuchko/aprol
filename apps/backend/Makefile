LINT := bin/golangci-lint
LINT_VERSION := v2.8.0

.PHONY: fmt lint

$(LINT): Makefile
	GOBIN="$(CURDIR)/bin" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION)

fmt: $(LINT)
	$(LINT) fmt ./...
	$(LINT) run --enable-only=wsl_v5 --fix ./...

lint: $(LINT)
	$(LINT) run ./...

COMPOSE := docker compose --env-file .env -f ../../compose.yaml

.PHONY: db-up db-stop migrate db-status

.env:
	@umask 077; set -C; cat .env.example > $@

db-up: .env
	@set -e; if grep -qx 'PGPASSWORD=' .env; then \
		password=$$(openssl rand -hex 24); \
		umask 077; tmp=$$(mktemp .env.XXXXXX); \
		sed "s/^PGPASSWORD=$$/PGPASSWORD=$$password/" .env > "$$tmp"; \
		mv "$$tmp" .env; \
	fi
	$(COMPOSE) up -d --wait postgres

db-stop:
	$(COMPOSE) stop postgres

migrate:
	go run ./cmd/migrate up

db-status:
	go run ./cmd/migrate status
