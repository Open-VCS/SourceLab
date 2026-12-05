# SourceLab Technical Overview

## Purpose

SourceLab is the web hosting and collaboration platform for Lore repositories.

It provides user accounts, organisations, projects, repository browsing, permissions, issues, comments, administration, and operational tooling around Lore.

## Technology stack

### Backend

- Go
- `net/http` routing with the standard `ServeMux` and explicit route patterns
- `database/sql` for database access
- GORM for schema creation and additive migration
- SQLite, PostgreSQL, MySQL, and MariaDB-compatible databases
- structured logging through the standard library `log` package

There is no linked Lore library and no Lore fork. SourceLab supervises the official, unmodified `loreserver` executable as a child process and talks to it through official gRPC and CLI interfaces.

### Frontend

- SvelteKit 2
- Svelte 5 runes
- TypeScript
- Zod 4 validation at the API boundary
- static production output served by the Go backend
- Vite development server for native hot reloading

### Repository engine

- the official, unmodified `loreserver` binary, supervised as a child process;
- official Lore gRPC APIs wherever an operation is exposed;
- the official Lore CLI only for operations that have no suitable RPC;
- real Lore repositories in persistent storage.

## Single application design

SourceLab ships as one deployable application: one Go process that serves the web UI, owns application metadata, supervises `loreserver`, and publishes Lore's native endpoints.

```text
SourceLab process
├── HTTP server and static asset server
├── REST API (/api/v1)
├── authentication, sessions, tokens, and permissions
├── organisations, projects, and repositories
├── issues and comments
├── Lore authorization endpoints (JWKS and grants)
├── GORM persistence layer
└── supervised official loreserver
        ├── gRPC endpoint (TCP)
        ├── QUIC endpoint (UDP)
        └── Lore repository storage

External stores
├── SQLite, PostgreSQL, MySQL, or MariaDB metadata
└── Lore repository data under the configured data root
```

The frontend is compiled and packaged with the Go application. During native development the SvelteKit development server may run beside the Go server for hot reloading; this does not create an additional production service.

## Process lifecycle

`cmd/sourcelab` owns lifecycle and operator commands:

```text
sourcelab serve        Start the HTTP server and supervise loreserver (default)
sourcelab migrate      Apply GORM schema creation without starting Lore
sourcelab healthcheck  Probe a running server's /health endpoint
```

`serve` starts SourceLab's authentication and key endpoints before launching Lore. Readiness requires both the database and the supervised daemon. Unexpected daemon termination makes the deployment unavailable rather than allowing an unauthenticated fallback. Shutdown stops the child while the auth endpoints are still available, with a bounded grace period.

## Persistence architecture

GORM is the schema and migration mechanism, reached through a bounded `internal/store` package. Application code uses `database/sql` with portable `?` placeholders; the store boundary rebinds placeholders for PostgreSQL.

The database layer owns:

- backend detection from `SOURCELAB_DATABASE_URL`;
- connection creation and dialect-specific configuration;
- GORM model definitions used for `AutoMigrate`;
- portable schema creation for a fresh installation;
- schema diagnostics used by readiness and operator tooling.

GORM models are persistence models. They must not become SourceLab's public API or core domain model.

Use explicit mapping between:

```text
HTTP DTOs
    ↕
Domain types and services
    ↕
Persistence stores
    ↕
GORM models and database
```

HTTP handlers, permission policies, Lore integration, and frontend-facing API models must not depend on GORM models or backend-specific database types.

## Supported database backends

### SQLite

SQLite is the default for:

- native development;
- local tests;
- lightweight single-node self-hosting.

Configure SQLite with foreign keys, WAL journal mode, a sensible busy timeout, bounded connection counts, and one active SourceLab application instance writing to the database file.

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

MariaDB is supported through the same MySQL driver family, but a SourceLab release must not claim a specific MariaDB version unless its migration and integration suites pass against that version.

Initial MySQL-family support should remain single-instance unless job claiming, locking, and concurrency behaviour have dedicated multi-replica tests.

## Backend selection

Select the backend using `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
[REDACTED:connection_string]localhost:5432/sourcelab?sslmode=disable
[REDACTED:connection_string]localhost:3306/sourcelab
```

The database URL scheme selects the backend. Domain services and route handlers must not branch on it.

## Portable schema rules

A fresh installation builds its schema from the current GORM models; `migrate` is additive and safe to repeat. There is no historical migration chain to maintain.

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
- assumptions that schema changes are transactional on every backend.

Where dialect-specific handling is genuinely required, branch inside the database layer and cover every supported backend with tests.

## Lore boundary

SourceLab calls the official Lore surfaces for:

- repository creation;
- repository validation and opening;
- history;
- revisions;
- directory trees;
- file content;
- comparisons;
- integrity checks;
- supported remote operations.

Lore identifiers remain opaque to SourceLab unless Lore explicitly defines their structure.

SourceLab does not parse repository files or duplicate Lore algorithms.

Repository creation is recorded only after native provisioning succeeds, so a failed create leaves no SourceLab repository row or browsable page. Stock Lore calls back into SourceLab synchronously during repository creation, so a database transaction must not be held across that RPC. A crash between the native create and the database insert can leave an unreferenced native repository; reconcile it by immutable Lore ID. Deletion retains a `deleting` row until cleanup completes so it can be retried.

## Application modules

```text
cmd/sourcelab          Process lifecycle, operator commands, HTTP wiring
internal/authapi       Registration, sessions, login, Lore token management
internal/projectapi    Organisations, memberships, projects, roles
internal/repoapi       Repository metadata, browsing, collaborators, commits
internal/issueapi      Issues and comments
internal/loreauth      Key issuance, JWKS, grant and token exchange
internal/lore          Official Lore CLI adapter
internal/loreserver    Supervised official loreserver and configuration
internal/store         GORM models, dialect handling, schema migration
apps/web               SvelteKit frontend
```

This is one module tree and one deployable application, not a set of independently deployed services.

## API

Routes are versioned under `/api/v1`:

```text
/api/v1/auth
/api/v1/user
/api/v1/organisations
/api/v1/repos
/api/v1/issues
/api/v1/comments
```

Lore's gRPC and QUIC endpoints are published by the supervised `loreserver` on their own ports, not through the HTTP API mux.

Health and readiness are exposed at `/health` and `/ready`.

## Data ownership

The configured SQL backend stores application metadata.

Lore owns repository contents under the Lore data root.

SourceLab stores an internal repository identifier and resolves it to a protected physical location. User-facing names are never physical paths.

## Authentication and permissions

Initial roles:

- Guest;
- Reporter;
- Developer;
- Maintainer;
- Owner.

All access checks happen in backend policy services. Frontend controls only reflect permissions; they do not enforce them.

SourceLab issues Lore tokens and publishes the signing keys Lore verifies. Use SourceLab's database as the authority for grants. Upstream Lore v0.15.0 skips the permission callback when the token carries a `resources` claim, so SourceLab-issued native tokens must omit that claim.

## Background work

Slow or recoverable work may run inside the SourceLab process against the configured database. The initial work queue must work correctly on SQLite, PostgreSQL, and MySQL using transactions and guarded state transitions. Backend-specific optimisations may be added only behind the database layer.

PostgreSQL remains the required backend for the first supported multi-replica deployment unless equivalent job-claiming and locking behaviour is proven on another backend.

## Build output

The production build produces:

1. compiled frontend assets under `apps/web/build`;
2. one `sourcelab` Go binary built from `./cmd/sourcelab`;
3. one runtime image containing the frontend, the binary, and the official `loreserver` and `lore` binaries when Docker is used.

The production build does not produce separate web, API, and Lore service images.
