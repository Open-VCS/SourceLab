# PROJECT KNOWLEDGE BASE

**Generated:** 2026-07-21
**Commit:** 38da1c6
**Branch:** Dev

## OVERVIEW

SourceLab is a hosted and self-managed web platform for creating, hosting, browsing, and collaborating on Lore repositories. Built as a Rust modular monolith with Actix Web backend and SvelteKit frontend, shipping as one `sourcelab` binary. Uses SeaORM for persistence with SQLite (dev), PostgreSQL (hosted), and MySQL support.

## STRUCTURE

```
SourceLab/
├── apps/web/           # SvelteKit frontend (TypeScript, Svelte 5 runes)
├── crates/
│   ├── server/         # Actix Web HTTP layer + binary entry point
│   ├── database/       # SeaORM persistence, entities, connection mgmt
│   ├── domain/         # Domain types, errors (no persistence deps)
│   └── migration/      # SeaORM migrations (portable SeaQuery)
├── scripts/dev.sh      # Dev orchestrator (backend + frontend)
├── Docs/               # Architecture, deployment, lore integration docs
├── ThirdParty/         # Lore binary (Git LFS)
└── Cargo.toml          # Workspace root (4 crates)
```

## WHERE TO LOOK

| Task                        | Location                                | Notes                                      |
| --------------------------- | --------------------------------------- | ------------------------------------------ |
| Add HTTP endpoint           | `crates/server/src/handlers.rs`           | Register in `routes.rs`, add OpenAPI schema |
| Add domain type             | `crates/domain/src/`                      | Must NOT depend on SeaORM                   |
| Add database entity         | `crates/database/src/entities/`           | SeaORM derive, add migration               |
| Add migration               | `crates/migration/src/migrator/`          | Use portable SeaQuery                       |
| Change API contract         | `crates/server/src/handlers.rs` + `apps/web/src/lib/api/` | Both must stay in sync        |
| Frontend page               | `apps/web/src/routes/`                    | SvelteKit file-based routing                |
| API client                  | `apps/web/src/lib/api/`                   | Zod schemas for type safety                 |
| Dev environment             | `scripts/dev.sh`                          | Starts both backend + frontend              |
| Database config             | `crates/database/src/config.rs`           | Reads `SOURCELAB_DATABASE_URL`              |
| Server config               | `crates/server/src/config.rs`             | Reads `SOURCELAB_API_BIND`, `STATIC_ASSETS_PATH` |

## CODE MAP

### Core Entry Points

| Symbol                  | Type     | Location                       | Role                                |
| ----------------------- | -------- | ------------------------------ | ----------------------------------- |
| `main()`                 | function | `crates/server/src/main.rs`      | CLI dispatch: serve/migrate/healthcheck |
| `cmd_serve()`            | function | `crates/server/src/main.rs:78`   | Connect DB, run migrations, start HTTP |
| `configure()`            | function | `crates/server/src/routes.rs:8`  | Register all HTTP routes            |
| `health()`               | function | `crates/server/src/handlers.rs:23` | GET /health endpoint              |
| `ready()`                | function | `crates/server/src/handlers.rs:44` | GET /ready endpoint               |
| `diagnostics()`          | function | `crates/server/src/handlers.rs:95` | GET /api/v1/diagnostics           |

### Domain Layer

| Symbol            | Type   | Location                       | Role                           |
| ----------------- | ------ | ------------------------------ | ------------------------------ |
| `DomainError`       | enum   | `crates/domain/src/error.rs`     | NotFound/InvalidOperation/Internal |
| `HealthResponse`    | struct | `crates/domain/src/health.rs:27` | Health check response shape    |
| `ReadinessResponse` | struct | `crates/domain/src/health.rs:42` | Readiness check response       |

### Database Layer

| Symbol           | Type   | Location                          | Role                             |
| ---------------- | ------ | --------------------------------- | -------------------------------- |
| `Database`         | struct | `crates/database/src/connection.rs:10` | SeaORM connection wrapper     |
| `DatabaseConfig`   | struct | `crates/database/src/config.rs:7`     | Pool config from env vars     |
| `health_check()`   | method | `crates/database/src/health.rs:19`    | Verify DB connectivity        |
| `run_migrations()` | function | `crates/migration/src/lib.rs:13`   | Apply pending migrations      |

## CONVENTIONS

### Rust

- **Edition 2024**, rust-version 1.96, resolver v2
- **Do NOT replace Actix Web** (mandatory per AGENT_PROMPT.md)
- **SeaORM entities must NOT leak** into handlers, DTOs, domain services, or Lore integration
- Use `thiserror` for error types, `utoipa` for OpenAPI schemas
- `cargo clippy -D warnings` enforced

### Frontend

- **SvelteKit 5 + Svelte 5 runes** (not legacy stores)
- **TypeScript strict mode** with `verbatimModuleSyntax` (use `type` keyword for type imports)
- **Biome 2** for linting (replaces ESLint+Prettier): spaces 2, single quotes, semicolons always
- **Zod 4** for API response validation
- **Static adapter** with relative paths (served behind Actix Web)

### Database

- Portable SeaQuery schema definitions (no PostgreSQL-only types)
- SQLite: enable foreign keys, WAL, busy timeout
- PostgreSQL: recommended for hosted/multi-replica
- MariaDB: only supported versions that pass dedicated compatibility suite

## ANTI-PATTERNS (THIS PROJECT)

- **NEVER** expose SeaORM `Model`/`ActiveModel`/`Entity` types through API handlers or domain services
- **NEVER** derive physical paths from user-controlled names (use generated UUIDs)
- **NEVER** edit Lore repository internals directly (must go through typed integration boundary)
- **NEVER** create separate `sourcelab-web`, `sourcelab-server`, or `lore-server` production services
- **Do NOT** assume DDL migrations are transactional on every backend
- **Do NOT** claim MariaDB compatibility based solely on MySQL driver usage
- **Do NOT** use raw SQL where SeaQuery can express the operation portably

## UNIQUE STYLES

- **One binary, one process**: Everything (UI, API, jobs, Lore transport) ships in a single `sourcelab` binary
- **Lore integration currently blocked**: `LoreStatus::Blocked` hardcoded in diagnostics (pending crate extraction)
- **Migration state hardcoded**: Always reports "applied" (not yet reading actual schema_version)
- **Git LFS**: `ThirdParty/lore/loreserver` tracked via LFS

## COMMANDS

```bash
# Development
./scripts/dev.sh                    # Start full dev environment
./scripts/dev.sh --smoke-test       # Start, verify health, stop

# Backend
cargo run -p sourcelab-server -- serve    # Start HTTP server
cargo run -p sourcelab-server -- migrate  # Apply migrations
cargo run -p sourcelab-server -- healthcheck  # Check health

# Frontend
npm --prefix apps/web run dev       # Vite dev server (hot reload)
npm --prefix apps/web run build     # Build for production
npm --prefix apps/web run check     # Svelte type-check
npm --prefix apps/web run lint      # Biome lint
npm --prefix apps/web run test      # Vitest

# Quality (from AGENT_PROMPT.md - not yet in CI)
cargo fmt --all --check
cargo clippy --workspace --all-targets --all-features -- -D warnings
cargo test --workspace --all-features
```

## NOTES

- **No CI/CD yet**: `.github/workflows/` does not exist despite documented requirements
- **No Docker**: `Dockerfile` and `docker-compose.yml` documented in DEPLOYMENT.md but not implemented
- **Rust edition 2024 + rust-version 1.96**: Future/unstable targets - may fail on current stable toolchain
- **Lore integration pending**: Requires crate extraction from `loreserver` binary
- **`.omo/` directory**: Internal agent tooling state (session continuation files)
- **`AGENT_PROMPT.md`**: Full implementation specification - read before making architectural changes
- **`DESIGN.md`**: Visual contract for UI (dark theme, token system, accessibility rules)
