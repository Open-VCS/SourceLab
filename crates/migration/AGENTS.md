# Migration crate guide

## SCOPE

`crates/migration` owns ordered, portable database schema changes and the
workspace migration entry points. It is consumed by the server and must not
leak SeaORM entity or persistence implementation details into domain APIs.

## MIGRATION DESIGN

- Define schema changes with SeaQuery/SeaORM migration APIs so SQLite,
  PostgreSQL, and MySQL remain supported. Use raw SQL only when SeaQuery cannot
  express the operation safely and portably.
- Keep migration modules ordered by timestamp-prefixed module names and register
  every module in that same explicit order.
- Each migration implements `up` and `down`. `up` applies its forward change;
  `down` reverses it without assuming DDL transactions.
- Preserve backend-neutral identifiers, types, indexes, and constraints. Do
  not infer MariaDB support from the MySQL driver without compatibility tests.

## PUBLIC HELPERS

- `run_migrations` calls `Migrator::up(db, None)` to apply all pending
  migrations.
- `rollback_last` calls `Migrator::down(db, Some(1))` to reverse one migration.
- Keep these helpers thin and return the underlying SeaORM database error.

## TESTING AND WORKFLOW

- Migration tests are consumer-owned: exercise them from the database/server
  consumer against its supported connection setup rather than coupling this
  crate to a private test database.
- When adding a migration, update ordered registration, implement both
  directions, and verify fresh installation plus one-step rollback.
- Do not edit generated databases, lockfiles, or vendor `Lore_repo` code while
  changing migrations.
