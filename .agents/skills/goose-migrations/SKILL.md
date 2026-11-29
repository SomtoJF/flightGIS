---
name: goose-migrations
description: Create and update PostgreSQL schema migrations with Goose. Use when changing the database schema or writing files under server/migrations.
---

# Goose migrations

## Instructions

- Keep migrations in `server/migrations` and use Goose timestamped SQL filenames.
- Every migration file must include Goose `Up` and `Down` sections.
- Put at most one SQL statement in each section of a migration file. Split additional changes into separate migration files.
- Make `Down` reverse the schema or data change from `Up`.
- Use `make -C server migrate-create name=<short_name>` to create a migration.
- Apply and inspect migrations with `make -C server migrate-up`, `migrate-down`, and `migrate-status`.
- Before completing a migration change, verify both sections contain no more than one SQL statement and the Goose directives are valid.
