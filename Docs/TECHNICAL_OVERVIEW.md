# SourceLab Technical Overview

## Purpose

SourceLab is the web hosting and collaboration platform for Lore repositories.

It provides user accounts, organisations, projects, repository browsing, permissions, issues, reviews, releases, administration, and operational tooling around Lore.

## Technology stack

### Backend

- Rust
- Actix Web
- Tokio
- SQLx
- SQLite and PostgreSQL
- OpenAPI
- tracing and structured logs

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
└── Lore integration
```

The production frontend is compiled and packaged with the Rust application. During native development, the SvelteKit development server may run beside the Rust server for hot reloading; this does not create an additional production service.

## Database support

SourceLab supports two SQL backends.

### SQLite

SQLite is the default for:

- native development;
- tests that do not specifically require PostgreSQL;
- lightweight single-node self-hosting.

SQLite must be configured with:

- foreign keys enabled;
- WAL journal mode;
- a sensible busy timeout;
- one SourceLab application instance writing to the database file.

SQLite must not be used for multi-replica deployments or storage on an unsafe network filesystem.

### PostgreSQL

PostgreSQL is recommended for:

- SourceLab Cloud;
- larger teams;
- high write concurrency;
- external database operations and managed backups;
- future multi-replica deployments.

### Backend selection

Select the backend using `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
postgres://sourcelab:password@localhost/sourcelab
```

The database layer must isolate backend-specific SQL. Route handlers and domain services must not branch directly on the database type.

Maintain separate migration sets where dialect differences require them:

```text
migrations/
├── sqlite/
└── postgres/
```

Both backends must implement the same application-level schema and behaviour. CI must run migrations and integration tests against both.

Prefer portable application-generated identifiers and types. Avoid PostgreSQL-only schema features in shared domain models unless a backend-specific representation is deliberately implemented.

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
crates/auth
crates/lore-integration
crates/storage
crates/jobs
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

The configured SQL backend stores application metadata.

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

The job implementation must support both SQLite and PostgreSQL. PostgreSQL-specific concurrency mechanisms may be used only behind the database abstraction.

Jobs cover slow or recoverable work such as repository creation, deletion, import, integrity checks, archives, and webhooks.

## Build output

The production build produces:

1. compiled frontend assets;
2. one `sourcelab` Rust binary;
3. one runtime image containing both when Docker is used.

The production build does not produce separate web, API, and Lore service images.
