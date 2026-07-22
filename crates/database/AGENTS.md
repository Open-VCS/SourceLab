## OVERVIEW
SeaORM persistence layer. It owns database infrastructure, persistence entities,
domain mappings, repositories, and an authentication adapter. Server services use
the repository/domain boundary; SeaORM `Entity`, `Model`, and `ActiveModel` types
remain inside this crate.

## STRUCTURE
- `src/lib.rs` — crate surface and repository re-exports.
- `src/config.rs` — `DatabaseConfig`, environment parsing, backend and pool settings.
- `src/connection.rs` — `Database` wrapper around `DatabaseConnection`.
- `src/health.rs` — connectivity and migration-status reporting.
- `src/error.rs` — database errors and domain-error conversion.
- `src/entities/` — SeaORM models and relations for users, sessions, organisations,
  memberships, projects, repositories, issues, comments, app metadata, and schema version.
- `src/repositories/` — persistence operations for those domain aggregates.
- `src/mapping/` — conversions between SeaORM models/active models and domain types.
- `src/auth.rs` — `sourcelab_auth` user/session repository adapter; not wired into
  the active runtime path.
- `tests/integration.rs` — in-memory SQLite integration coverage.

## LAYERS
- **Entities** describe tables and relations only. Do not use their `Model`,
  `ActiveModel`, or `Entity` types outside this crate.
- **Mapping** is the translation boundary. Keep UUID, timestamp, defaults, and
  persistence representation details here; do not duplicate conversions in callers.
- **Repositories** wrap `&DatabaseConnection`, perform SeaORM queries, and return
  domain values. They are not the same thing as entities and must not expose entities.
  Add persistence behavior here rather than in handlers or domain code.
- **`auth.rs`** is an inactive implementation of the auth crate's user/session
  repository traits. The active server wiring is `crates/server/src/authentication.rs`.

## CONNECTION, CONFIG, AND HEALTH
- `DatabaseConfig` reads `SOURCELAB_DATABASE_URL` and pool-related environment
  settings; keep URL parsing and backend selection in `config.rs`.
- `Database::new` establishes the SeaORM connection. Call
  `apply_sqlite_pragmas()` for SQLite: `foreign_keys=ON`, `journal_mode=WAL`,
  and `busy_timeout=5000`.
- `health_check()` performs a lightweight connectivity check and probes
  `seaql_migrations`. Its applied-count and last-migration values are not yet
  authoritative; do not turn it into a schema scan or expensive diagnostic query.

## MIGRATIONS AND PORTABILITY
- Migrations live in `crates/migration`; this crate consumes the migration API.
- Preserve SQLite, PostgreSQL, and MySQL portability. Keep dialect-specific behavior
  at the backend edge and use SeaQuery/SeaORM where the existing policy permits.
- Do not expose migration internals or persistence entities through server APIs.

## TESTS
- Use the in-memory SQLite fixture in `tests/integration.rs`; do not depend on files,
  repository paths, or an external database.
- Integration coverage exercises connection setup, SQLite pragmas, health before and
  after migrations, migration state, foreign-key enforcement, and domain round trips
  across users, organisations, projects, repositories, memberships, issues, and comments.
