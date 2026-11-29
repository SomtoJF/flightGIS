SHELL := /bin/sh
.DEFAULT_GOAL := start

COMPOSE_FILE := docker/docker-compose.yml
MIGRATIONS_DIR := migrations

.PHONY: start db infra-down run migrate-up migrate-down migrate-status migrate-create

start:
	$(MAKE) infra-down
	$(MAKE) db
	$(MAKE) run

db:
	docker compose -f $(COMPOSE_FILE) up -d

infra-down:
	docker compose -f $(COMPOSE_FILE) down

run:
	CompileDaemon -build="go build -o flightGIS ./cmd" -command="./flightGIS"

migrate-up:
	docker compose -f $(COMPOSE_FILE) up -d --wait postgres
	go run ./cmd/migrate up

migrate-down:
	docker compose -f $(COMPOSE_FILE) up -d --wait postgres
	go run ./cmd/migrate down

migrate-status:
	docker compose -f $(COMPOSE_FILE) up -d --wait postgres
	go run ./cmd/migrate status

migrate-create:
	@test -n "$(name)" || (echo "usage: make migrate-create name=<migration_name>" >&2; exit 1)
	migrate create -ext sql -dir $(MIGRATIONS_DIR) -seq $(name)
