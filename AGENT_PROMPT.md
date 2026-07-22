# Build the SourceLab Initial Prototype

You are the lead engineer and integration owner for SourceLab.

Build a functional initial prototype. Delegate bounded work where useful, but remain responsible for architecture, integration, review, testing, documentation, and final delivery.

## Product

SourceLab is the hosted and self-managed web platform for Lore repositories.

Lore owns repository format, revisions, history, comparisons, integrity, and source-control protocol semantics. SourceLab owns accounts, organisations, projects, permissions, repository presentation, issues, administration, and operations.

SourceLab supports Lore only.

## Repository

The repository currently contains documentation only. Read `README.md` and every document under `Docs/` before implementation.

## Required stack

### Backend

- Rust
- Actix Web
- Tokio
- SeaORM
- SeaORM Migration and SeaQuery
- SQLite, PostgreSQL, and MySQL
- MariaDB compatibility when verified by its dedicated suite
- OpenAPI
- structured logging and tracing

Do not replace Actix Web.

Use the latest stable SeaORM release available at implementation time. Do not use a SeaORM release candidate or other pre-release without an ADR explaining why it is necessary.

### Frontend

- SvelteKit
- TypeScript
- strongly typed API models
- production assets compiled and served by Actix Web
- Vite development server for hot reloading

## Runtime requirements

Docker must be optional.

Support these modes:

1. native development with SQLite;
2. native single-node execution with SQLite, PostgreSQL, MySQL, or a tested MariaDB version;
3. one SourceLab container with SQLite;
4. one SourceLab container with an external SQL service.

The production SourceLab application remains one binary and one application process containing:

- the compiled web UI;
- the Actix Web API;
- authentication and permissions;
- organisations, projects, issues, and administration;
- background jobs;
- Lore transport endpoints;
- the SeaORM persistence layer;
- direct Lore repository integration.

Do not create separate `sourcelab-web`, `sourcelab-server`, or `lore-server` production services.

## Native development experience

The default development setup must not require Docker or a separately installed database server.

Use SQLite through:

```dotenv
SOURCELAB_DATABASE_URL=sqlite://./.data/sourcelab.db?mode=rwc
```

Provide:

```bash
just dev
```

The command must validate dependencies, create local data directories, apply SeaORM migrations, start the Actix server, start the SvelteKit development server, proxy API traffic correctly, forward signals, and clean up child processes.

The backend and frontend commands must also be independently documented and usable.

Developers must be able to test the production shape natively by building the frontend and running the single Rust server without Docker.

## Persistence requirements

SeaORM is the application persistence boundary.

Use SeaORM for entities, relations, queries, transactions, and connection management. Use SeaORM Migration and SeaQuery for schema migrations.

Do not expose SeaORM `Model`, `ActiveModel`, `Entity`, `Relation`, or backend-specific types through:

- Actix handlers;
- API DTOs;
- domain services;
- permission policies;
- Lore integration interfaces.

Define domain-facing repository traits and map explicitly between domain models and SeaORM persistence models.

Select the backend from `SOURCELAB_DATABASE_URL`:

```text
sqlite://...
postgres://...
mysql://...
```

Support SQLite, PostgreSQL, and MySQL as first-class tested backends.

Treat MariaDB as supported only for versions that pass a dedicated migration, integration, backup, and restore suite. Do not claim compatibility based solely on use of the MySQL driver.

SQLite is the default for development and lightweight single-node self-hosting. Enable foreign keys, WAL, a busy timeout, and bounded connections. It must not be used for multiple SourceLab replicas.

PostgreSQL is the recommended default for hosted deployments, high concurrency, and the first supported multi-replica configuration.

MySQL is an alternative external database for single-instance and ordinary hosted deployments. Do not claim multi-replica MySQL support until job claiming and concurrency behaviour have dedicated tests.

Use one migration crate:

```text
migration/
├── Cargo.toml
└── src/
    ├── lib.rs
    ├── main.rs
    └── mYYYYMMDD_HHMMSS_description.rs
```

Write migrations with portable SeaQuery schema statements. Branch on the SeaORM database backend only where a real dialect difference requires it, and cover every supported branch with tests.

Do not assume DDL migrations are transactional on every database.

Use portable schema choices:

- application-generated UUIDs or equivalent identifiers;
- UTC timestamps;
- explicit foreign keys and unique constraints;
- portable column types;
- deterministic ordering;
- explicit transactions.

Avoid PostgreSQL-only types, MySQL coercion assumptions, SQLite type-affinity assumptions, backend-specific collations, and raw SQL where SeaQuery is sufficient.

Run migrations and integration tests against SQLite, PostgreSQL, and MySQL in CI. Run the same suite against every MariaDB version SourceLab claims to support.

## Inspect Lore first

Before implementing repository features, locate and inspect the current Lore project and `loreserver`.

Determine:

- which reusable Rust crates already exist;
- which repository operations are available;
- how Lore remote transport works;
- which functionality is trapped inside the `loreserver` binary;
- which APIs need extraction into shared crates.

Use this integration order:

1. link reusable Lore crates directly;
2. extract reusable functionality from `loreserver` into shared crates;
3. add a typed adapter over stable Lore APIs;
4. temporarily run `loreserver` as a child process only if direct integration is not yet possible.

A separately deployed Lore service is not acceptable for the normal architecture.

## Target architecture

```text
Browser and Lore clients
         │
         ▼
One SourceLab application
├── compiled SvelteKit UI
├── Actix Web API
├── authentication and permissions
├── organisations and projects
├── issues and comments
├── background jobs
├── Lore transport endpoints
├── SeaORM persistence layer
└── embedded Lore integration
         │
         ├── SQLite, PostgreSQL, or MySQL metadata
         └── Lore repositories
```

Start as a modular monolith. Use Rust modules or crates for boundaries instead of network services.

SourceLab must never edit Lore repository internals directly.

## Prototype scope

Deliver a vertical slice in which a user can:

1. start SourceLab natively with one command and no Docker;
2. register and log in;
3. create an organisation or personal project;
4. create a real Lore repository;
5. browse directories and files;
6. view history and a revision;
7. compare two repository states;
8. configure repository visibility;
9. access private repositories according to permissions;
10. create an issue and comment;
11. restart without losing data;
12. run equivalent metadata workflows with SQLite, PostgreSQL, and MySQL;
13. optionally run the packaged application through Docker.

Implement remote Lore access only through a real supported mechanism. Do not create fake transport endpoints.

## Suggested source structure

```text
SourceLab/
├── apps/
│   ├── server/
│   └── web/
├── crates/
│   ├── domain/
│   ├── database/
│   ├── entities/
│   ├── auth/
│   ├── lore-integration/
│   ├── storage/
│   └── jobs/
├── migration/
├── scripts/              # Node ESM orchestration modules
├── justfile              # Development commands
├── tests/
│   ├── integration/
│   └── e2e/
├── deploy/
├── Docs/
│   └── adr/
├── Cargo.toml
├── docker-compose.yml
└── README.md
```

These are source boundaries, not deployable services.

## Core requirements

### Identity and permissions

Implement users, Argon2id password credentials, secure sessions, organisations, membership, projects, repository visibility, and reusable backend permission policies.

Use Guest, Reporter, Developer, Maintainer, and Owner roles.

### Repository storage

Use generated internal storage identifiers. Never derive physical paths from user-controlled names. Prevent traversal, unsafe symlinks, incomplete creation, and cross-repository access.

Keep SQL metadata separate from Lore repository data.

### Lore integration

Implement real typed operations for repository creation, opening, validation, tree browsing, file reading, history, revisions, comparison, integrity checks, deletion, and supported remote access.

Integration tests must use real Lore repositories.

### API and frontend

Create functional endpoints and pages for registration, login, organisations, projects, repository creation, repository browsing, history, revision details, comparisons, settings, issues, comments, health, and readiness.

Never expose physical repository paths.

### Operations

Provide one production SourceLab binary and optional application image containing the Rust server, compiled frontend assets, SeaORM integration, and Lore integration.

Provide portable migrations, persistent repository storage, health checks, background jobs, backup and restore tooling, native development documentation, and Docker deployment documentation.

## Execution order

1. Read the documentation and inspect Lore.
2. Record ADRs for Lore integration, SeaORM, database portability, and the single-process architecture.
3. Create the Cargo workspace, Actix Web server, SvelteKit frontend, SeaORM database layer, migration crate, configuration, logging, and health endpoints.
4. Implement `just dev` and prove native SQLite development works without Docker.
5. Add PostgreSQL and MySQL and run equivalent migration and integration tests across all three.
6. Add MariaDB compatibility only after its dedicated suite passes.
7. Build the production frontend and serve it from Actix Web.
8. Define the SourceLab domain and typed Lore integration boundary.
9. Implement authentication, organisations, projects, repository metadata, storage allocation, and permissions.
10. Implement real Lore operations and supported transport endpoints in the SourceLab process.
11. Build repository and issue APIs and frontend pages.
12. Complete persistence, backup, restore, and optional Docker packaging.
13. Verify from clean SQLite, PostgreSQL, and MySQL environments.

## Verification

Run and report the real results of:

```bash
cargo fmt --all --check
cargo clippy --workspace --all-targets --all-features -- -D warnings
cargo test --workspace --all-features
npm --prefix apps/web run check
npm --prefix apps/web run lint
npm --prefix apps/web run test
npm --prefix apps/web run build
./scripts/dev.sh --smoke-test
```

Run the backend migration and integration suite against:

```text
sqlite://...
postgres://...
mysql://...
```

Run the same suite against each MariaDB version claimed supported.

Also verify the optional Docker packaging:

```bash
docker compose config
docker compose build
docker compose up -d
docker compose ps
```

Add smoke tests that verify registration, login, creation of a real Lore repository, tree and history views, private permissions, persistence across restart, and backup/restore.

Do not report unexecuted commands as passing. Do not present mocks or placeholders as completed functionality.

## Final report

Include:

- what was built;
- how native development works;
- how SeaORM is isolated from domain and API layers;
- how SQLite, PostgreSQL, and MySQL are supported and tested;
- which MariaDB versions are verified, if any;
- how the single-process architecture works;
- how Lore is integrated;
- how to run SourceLab without Docker;
- how to run it with Docker;
- supported and unsupported Lore operations;
- known limitations and security risks;
- backup and restore instructions for each supported database family;
- exact final verification commands and results.
