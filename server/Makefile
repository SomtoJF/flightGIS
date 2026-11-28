SHELL := /bin/sh
.DEFAULT_GOAL := start

COMPOSE_FILE := docker/docker-compose.yml
MIGRATIONS_DIR := migrations
DATABASE_URL ?= postgres://postgres:root@localhost:5432/postgres?sslmode=disable
export DATABASE_URL

GOOSE_VERSION := v3.26.0
COMPILE_DAEMON_VERSION := v1.4.0

.PHONY: start db run migrate-up migrate-down migrate-status migrate-create

start:
	$(MAKE) db
	$(MAKE) run

db:
	docker compose -f $(COMPOSE_FILE) up -d postgres

run:
	go run github.com/githubnemo/CompileDaemon@$(COMPILE_DAEMON_VERSION) --command="go run ./cmd"

migrate-up:
	go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" up

migrate-down:
	go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" down

migrate-status:
	go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" status

migrate-create:
	@test -n "$(name)" || (echo "usage: make migrate-create name=<migration_name>" >&2; exit 1)
	go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir $(MIGRATIONS_DIR) create $(name) sql
