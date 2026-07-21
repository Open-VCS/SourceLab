# SourceLab Technical Overview

## Purpose

SourceLab is the web hosting and collaboration platform for Lore repositories.

It provides user accounts, organisations, projects, repository browsing, permissions, issues, reviews, releases, administration, and operational tooling around Lore.

## Technology stack

### Backend

- Rust
- Actix Web
- Tokio
- SeaORM
- SeaORM Migration and SeaQuery
- SQLite, PostgreSQL, and MySQL-compatible databases
- OpenAPI
- tracing and structured logs

SeaORM uses database drivers internally, but SourceLab application code should use SeaORM rather than direct driver-specific queries except where a measured backend-specific operation requires an isolated escape hatch.

Use the latest stable SeaORM release available when implementation begins. Do not adopt a release candidate or other pre-release version without an Architecture Decision Record explaining the need and upgrade risk.

### Frontend

- SvelteKit
- TypeScript
- strongly typed API models
- static production output served by Actix Web
- Vite development server for native hot reloading

### Repository engine

- reusable Lore Rust crates linked into SourceLab;
- typed in-process integration;
- real Lore repositories in persistent storage.

## Single application design

SourceLab has one production application binary and one application image.

```text
SourceLab binary
├── HTTP server
├── frontend asset server
├── REST API
├── authentication and permissions
├── organisations and projects
├── repository orchestration
├── issues and collaboration
├── background jobs
├── Lore transport endpoints
├── SeaORM persistence layer
└── Lore integration
```

The production frontend is compiled and packaged with the Rust application. During native development, the SvelteKit development server may run beside the Rust server for hot reloading; this does not create an additional production service.

## Persistence architecture

SeaORM is the application persistence boundary.

The database layer owns:

- connection creation through `Database::connect` and `ConnectOptions`;
- backend detection from the database URL;
- SeaORM entities and relations;
- ActiveModel persistence;
- transactions;
- migrations;
- backend-specific query fragments when unavoidable;
- fixtures and database integration tests.

SeaORM entities are persistence models. They must not become SourceLab's public API or core domain model.

Use explicit mapping between:

```text
HTTP DTOs
    ↕
Domain models and services
    ↕
Persistence repositories
    ↕
SeaORM entities and database
```

Actix handlers, permission policies, Lore integration, and frontend-facing API models must not depend on `Entity`, `Model`, `ActiveModel`, or backend-specific database types.

## Supported database backends

### SQLite

SQLite is the default for:

- native development;
- local tests;
- lightweight single-node self-hosting.

Configure SQLite with:

- foreign keys enabled;
- WAL journal mode;
- a sensible busy timeout;
- bounded connection counts;
- one active SourceLab application instance writing to the database file.

SQLite must not be used for multiple SourceLab replicas or on an unsafe network filesystem.

### PostgreSQL

PostgreSQL is the recommended default for:

- SourceLab Cloud;
- larger teams;
- high write concurrency;
- managed database operations and backups;
- multi-replica deployments;
- advanced operational observability.

### MySQL and MariaDB

MySQL is supported for organisations that already operate the MySQL ecosystem.

MariaDB uses the same SeaORM MySQL driver family, but a SourceLab release must not claim MariaDB support unless its migration and integration suites pass against the declared MariaDB version.

Initial MySQL-family support should remain single-instance unless job claiming, locking, and concurrency behaviour have dedicated multi-replica tests.

## Backend selection

Select the backend using `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
postgres://sourcelab:password@localhost/sourcelab
mysql://sourcelab:password@localhost/sourcelab
```

The database URL scheme selects the SeaORM backend. Domain services and route handlers must not branch on it.

## Portable schema rules

Use a schema-first migration workflow and portable SeaQuery definitions wherever possible.

Prefer:

- application-generated UUIDs or similarly portable identifiers;
- UTC timestamps;
- explicit unique constraints and foreign keys;
- portable text, integer, boolean, binary, and timestamp columns;
- normalised relational data where backend JSON behaviour would diverge;
- explicit ordering for paginated queries;
- transactions around multi-step state changes.

Avoid relying on:

- PostgreSQL-only array, enum, range, or partial-index behaviour;
- MySQL-specific unsigned semantics or implicit coercion;
- SQLite's permissive type affinity;
- backend-generated identifiers with incompatible retrieval semantics;
- unbounded text comparisons with backend-dependent collations;
- raw SQL when SeaQuery can express the operation portably;
- assumptions that DDL migrations are transactional on every backend.

Where dialect-specific handling is genuinely required, branch inside the migration or database crate using SeaORM's database-backend information and cover every supported backend with tests.

## Migrations

Use one SeaORM migration crate:

```text
migration/
├── Cargo.toml
└── src/
    ├── lib.rs
    ├── main.rs
    └── mYYYYMMDD_HHMMSS_description.rs
```

Migrations should use SeaQuery schema statements by default. Raw SQL is acceptable only when the operation cannot be represented safely and portably.

Each migration must be tested from:

- an empty SQLite database;
- an empty PostgreSQL database;
- an empty MySQL database;
- the previous supported schema version on each backend.

MariaDB must run the same suite before SourceLab claims compatibility with a particular MariaDB release.

Because migration atomicity differs by backend, migrations must be restart-safe where practical and must not assume every database rolls back DDL on failure.

## Lore boundary

SourceLab calls Lore through a typed Rust API for:

- repository creation;
- repository opening and validation;
- history;
- revisions;
- directory trees;
- file content;
- comparisons;
- integrity checks;
- supported remote operations.

Lore identifiers remain opaque to SourceLab unless Lore explicitly defines their structure.

SourceLab does not parse repository files or duplicate Lore algorithms.

## Application modules

Suggested Rust modules or crates:

```text
apps/server
crates/domain
crates/database
crates/entities
crates/auth
crates/lore-integration
crates/storage
crates/jobs
migration
```

Suggested frontend location:

```text
apps/web
```

This structure is a monorepo and modular monolith, not a set of independently deployed services.

## API

Use versioned routes such as:

```text
/api/v1/auth
/api/v1/users
/api/v1/organisations
/api/v1/projects
/api/v1/repositories
/api/v1/issues
/api/v1/jobs
/api/v1/admin
```

Lore transport endpoints may use separate route prefixes or ports where required by the protocol, but they are served by the same SourceLab process.

## Data ownership

The configured SQL backend stores application metadata through SeaORM.

Lore owns repository contents under the repository root.

SourceLab stores an internal repository identifier and resolves it to a protected physical location. User-facing names are never physical paths.

## Authentication and permissions

Initial roles:

- Guest;
- Reporter;
- Developer;
- Maintainer;
- Owner.

All access checks happen in backend policy services. Frontend controls only reflect permissions; they do not enforce them.

## Background work

A database-backed job queue may run inside the SourceLab process.

The initial job queue must work correctly on SQLite, PostgreSQL, and MySQL using transactions and guarded state transitions. Backend-specific optimisations may be added only behind the database layer.

PostgreSQL remains the required backend for the first supported multi-replica deployment unless equivalent job-claiming and locking behaviour is proven on another backend.

Jobs cover slow or recoverable work such as repository creation, deletion, import, integrity checks, archives, and webhooks.

## Build output

The production build produces:

1. compiled frontend assets;
2. one `sourcelab` Rust binary;
3. one runtime image containing both when Docker is used.

The production build does not produce separate web, API, and Lore service images.
