## OVERVIEW
SeaORM persistence layer: connection, config, health, migrations-facing entities, backend-specific tuning.

## STRUCTURE
- `src/` — crate implementation.
- `src/entities/` — SeaORM entity modules only.
- `tests/` — integration coverage only.

## WHERE TO LOOK
- `src/lib.rs` — crate surface; module wiring.
- `src/connection.rs` — `Database` wrapper; connect / pool / backend selection.
- `src/config.rs` — `DatabaseConfig`; `SOURCELAB_DATABASE_URL`; pool sizing knobs.
- `src/health.rs` — `SELECT 1`; backend / migration / pool status payload.
- `src/entities/` — `app_metadata`, `schema_version`; persistence-only models.
- `tests/integration.rs` — in-memory SQLite integration coverage.

## CONVENTIONS
- `DatabaseConfig` from env only; no ad hoc URL parsing outside config.
- SQLite init pragmas mandatory: `foreign_keys=ON`, `WAL`, `busy_timeout=5000`.
- Health check stays cheap; no schema scans, no heavy queries.
- Entity code stays local to `src/entities/`; no leaking `Model` / `ActiveModel` upward.
- Backend portability first: SQLite, PostgreSQL, MySQL paths stay aligned.
- MariaDB treated as conditional MySQL compatibility; only suite-passed versions.

## ANTI-PATTERNS
- No raw SQL for routine connection / health / metadata flows when SeaORM or SeaQuery can express it.
- No backend-specific assumptions in shared code; gate quirks at backend edge.
- No filesystem or repo-path coupling in tests; use in-memory SQLite fixtures.
- No direct entity access from handlers or domain callers.
- No silent fallback if `SOURCELAB_DATABASE_URL` missing or invalid.
