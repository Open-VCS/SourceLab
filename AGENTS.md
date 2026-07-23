# SourceLab project guide

## Overview

SourceLab is a hosted and self-managed platform for creating, hosting,
browsing, and collaborating on Lore repositories. It is a Rust modular
monolith with an Actix Web backend and SvelteKit frontend, shipped as one
`sourcelab` binary/process. SeaORM provides persistence for SQLite,
PostgreSQL, and MySQL; MariaDB support requires the compatibility suite.

## Repository map and nearest guides

```text
apps/web/                 SvelteKit 2 frontend with Svelte 5 runes
crates/domain/            domain types and errors; no persistence dependency
crates/database/          SeaORM connection, entities, mapping, repositories
crates/migration/         portable SeaQuery/SeaORM migrations
crates/server/            Actix Web API, services, routes, binary entrypoint
crates/auth/              authentication primitives and session support
crates/lore-integration/  current first-party Lore boundary
Lore_repo/                vendored Lore source; never edit
scripts/                  Node ESM orchestration modules
justfile                  development commands
```

> **Note:** `Lore_repo/` is read-only vendor code. Do not integrate with or modify it — reference only. SourceLab must use the Lore CLI to interact with Lore.

`crates/lore-integration` is a current workspace member and a server
dependency. It is the typed boundary; `Lore_repo` remains vendor code and must
not be modified or treated as an application module.

Read the nearest guide before changing local code:

- Frontend: `apps/web/AGENTS.md`, then `apps/web/src/lib/api/AGENTS.md` for
  transport and schemas.
- Server: `crates/server/AGENTS.md`, then
  `crates/server/src/lore/AGENTS.md` for Lore supervision.
- Migrations: `crates/migration/AGENTS.md`.
- Also consult `crates/database/AGENTS.md`, `crates/domain/AGENTS.md`,
  `crates/auth/AGENTS.md`, and `crates/lore-integration/AGENTS.md`.

## Where to look

| Change | Starting point |
| --- | --- |
| Add or alter an HTTP endpoint | `crates/server/src/handlers/`, `routes.rs`, `main.rs` |
| Add endpoint business logic | `crates/server/src/services/` |
| Change an API contract | server handler DTOs + `apps/web/src/lib/api/` |
| Add a domain type or error | `crates/domain/src/` |
| Add persistence behavior | `crates/database/src/repositories/` and `mapping/` |
| Add or change a SeaORM entity | `crates/database/src/entities/` |
| Add a schema migration | `crates/migration/src/migrator/`; read its guide |
| Change authentication/session behavior | `crates/auth/src/` and server auth wiring |
| Change a frontend page | `apps/web/src/routes/` |
| Change frontend transport/schema validation | `apps/web/src/lib/api/`; read its guide |
| Change database configuration | `crates/database/src/config.rs` |
| Change server configuration | `crates/server/src/config.rs` |

Keep handlers thin: HTTP translation belongs in handlers, business rules in
services/domain code, and persistence access in database repositories/mapping.

## Architecture constraints

- One binary, one process: UI and API ship together. If jobs, Lore transport,
  or Lore integration are enabled, they join the same `sourcelab` process; do
  not create separate `sourcelab-web`, `sourcelab-server`, or `lore-server`
  production services.
- Do not expose SeaORM `Entity`, `Model`, or `ActiveModel` types through
  handlers, DTOs, domain services, or the Lore integration boundary.
- The domain crate must not depend on SeaORM.
- Do not derive physical paths from user-controlled names; use generated UUIDs.
- Never edit `Lore_repo` vendor internals directly.
- Use portable SeaQuery/SeaORM migration definitions; do not assume DDL
  migrations are transactional on every backend.
- Do not use raw SQL where SeaQuery expresses the operation portably.
- Do not claim MariaDB support from the MySQL driver alone.

## Rust, database, and frontend contract

- Rust edition 2024, rust-version 1.96, resolver v2; Actix Web is required.
- Use `thiserror` for errors and `utoipa` for OpenAPI schemas; clippy with
  `-D warnings` is enforced.
- SQLite uses foreign keys, WAL, and a busy timeout. PostgreSQL is recommended
  for hosted, larger, and multi-replica deployments.
- Database health diagnostics probe `seaql_migrations`, but applied counts and
  last-migration values are not yet authoritative.
- SvelteKit 2/Svelte 5 runes, strict TypeScript with `verbatimModuleSyntax`,
  Zod 4 at API boundaries, and path-relative static adapter output.
- Biome 2 owns frontend formatting/linting: two spaces, single quotes,
  semicolons. The API child guide owns transport details.

## Commands

```bash
# Development
just dev
just smoke

# Backend
cargo run -p sourcelab-server -- serve
cargo run -p sourcelab-server -- migrate
cargo run -p sourcelab-server -- healthcheck

# Frontend
npm --prefix apps/web run dev
npm --prefix apps/web run build
npm --prefix apps/web run check
npm --prefix apps/web run lint
npm --prefix apps/web run test

# Quality
cargo fmt --all --check
cargo clippy --workspace --all-targets --all-features -- -D warnings
cargo test --workspace --all-features
```
