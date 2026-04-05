COMPOSE ?= docker compose

.PHONY: up down seed test coverage

up:
	$(COMPOSE) up --build

down:
	$(COMPOSE) down -v

seed:
	$(COMPOSE) run --rm api /usr/local/bin/seed

test:
	go test ./...

coverage:
	go test ./... -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -n 1
