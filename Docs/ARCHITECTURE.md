# SourceLab Architecture

## Architectural goals

SourceLab provides the web, collaboration, account, permission, and operational layer around Lore repositories.

The initial architecture is deliberately simple:

- one deployable SourceLab application;
- one SourceLab application process in production;
- one modular monolith internally;
- Lore integrated through reusable Rust crates;
- SeaORM as the persistence boundary;
- SQLite for easy native development and lightweight single-node hosting;
- PostgreSQL as the recommended hosted and multi-replica backend;
- MySQL and tested MariaDB versions as supported deployment alternatives;
- repository data stored separately from application metadata.

## Context

```text
Web browsers                 Lore clients
     │                            │
     └──────────────┬─────────────┘
                    ▼
          SourceLab application
          ├── compiled web UI
          ├── Actix Web API
          ├── authentication
          ├── organisations and projects
          ├── permissions
          ├── issues and collaboration
          ├── background jobs
          ├── Lore transport endpoints
          ├── SeaORM persistence layer
          └── embedded Lore integration
                    │
          ┌─────────┴─────────┐
          ▼                   ▼
 SQLite/Postgres/MySQL   Lore repositories
```

## Runtime forms

### Native development

The SvelteKit development server and Actix Web server run as local processes, coordinated by `scripts/dev.sh`. SQLite removes the need for a database container or system service.

### Production and self-hosting

The production build uses one `sourcelab` binary. It serves compiled frontend assets, API endpoints, background work, Lore transport, and repository integration.

Docker is optional. The same binary must run directly on the host or inside a container.

There must not be separate `sourcelab-web`, `sourcelab-server`, and `lore-server` production services.

## Why one process

A single process provides the best initial operational model:

- one application to install and upgrade;
- one health and readiness surface;
- one log and tracing stream;
- no private network protocol between SourceLab and Lore;
- no duplicated authentication or permission checks;
- simpler self-hosting;
- easier coordination between metadata and repository operations;
- fewer failure modes.

A process boundary should be introduced only if measured isolation, security, or scaling requirements justify it later.

## Frontend delivery

The SvelteKit frontend is built for production and served by Actix Web.

During development, Vite provides hot reloading and proxies API requests to Actix Web. This is a development convenience, not a production topology.

A Node.js runtime is not part of the normal production application.

## Lore integration

The target integration is direct use of reusable Lore Rust crates from the SourceLab process.

If required functionality currently exists only inside the `loreserver` executable, extract it into reusable crates shared by `loreserver` and SourceLab.

A managed `loreserver` child process is permitted only as a temporary migration step. It is not the target architecture.

## Ownership boundaries

### SourceLab owns

- user accounts and sessions;
- organisations, teams, and membership;
- projects and repository metadata;
- access control and visibility;
- issues, comments, reviews, and releases;
- audit records;
- background jobs and webhooks;
- administration;
- public HTTP endpoints;
- application lifecycle and health.

### Lore owns

- repository format;
- repository creation and validation;
- revisions and history;
- source trees and file contents;
- repository comparisons;
- repository integrity rules;
- remote source-control semantics.

SourceLab must never edit Lore repository internals directly. All repository operations pass through the typed Lore integration boundary.

## Modular monolith

Keep these modules distinct inside the application:

- identity;
- organisations;
- projects;
- repositories;
- permissions;
- collaboration;
- Lore integration;
- database;
- storage;
- jobs;
- administration;
- HTTP presentation.

These boundaries should be enforced through Rust crates or modules, not network services.

## Persistence boundary

SeaORM is confined to the persistence side of the application.

```text
Actix handlers
     │
     ▼
Domain services and permission policies
     │
     ▼
Repository traits defined by the domain/database boundary
     │
     ▼
SeaORM repository implementations
     │
     ▼
SeaORM entities, transactions, and database connection
```

The domain layer must not expose or accept SeaORM `Model`, `ActiveModel`, `Entity`, `Relation`, or database-backend types.

The database crate owns:

- SeaORM connection creation and pool configuration;
- entity definitions and relations;
- persistence repository implementations;
- transactions;
- migration invocation;
- backend detection;
- isolated backend-specific operations;
- database fixtures and integration tests.

This prevents SeaORM from becoming the domain model and preserves the option to change persistence implementation later.

## Database portability

SourceLab officially targets:

- SQLite;
- PostgreSQL;
- MySQL;
- MariaDB versions that pass the compatibility suite.

Use one SeaORM migration crate and portable SeaQuery schema definitions. Do not maintain independent schemas unless a proven database limitation makes a small backend-specific branch unavoidable.

All supported backends must preserve the same application-level invariants, including:

- identifiers;
- uniqueness;
- foreign keys;
- transaction boundaries;
- permission behaviour;
- issue and membership state transitions;
- job state transitions;
- pagination ordering;
- audit ordering.

### SQLite constraints

SQLite is single-instance only. Enable foreign keys, WAL, and a busy timeout. Keep its database file on reliable local storage.

### PostgreSQL constraints

PostgreSQL is required for the first supported multi-replica SourceLab operation and is preferred for hosted deployments or high concurrency.

### MySQL-family constraints

MySQL is supported for single-instance and ordinary hosted deployments once its full migration and integration suite passes.

Do not claim MariaDB compatibility merely because it uses the same driver. Test and publish the supported MariaDB versions.

Avoid database features whose semantics differ materially across the supported family unless they are hidden behind a tested persistence abstraction.

## Repository lifecycle

### Creation

1. SourceLab authenticates and authorises the request.
2. SourceLab creates repository metadata in a pending state inside a database transaction.
3. SourceLab allocates a generated internal storage identifier.
4. SourceLab invokes Lore through the in-process integration.
5. Lore creates and validates the repository.
6. SourceLab records the repository as ready.
7. Failure paths clean up partial repository data and retain auditable job state.

### Read operation

1. The request reaches the SourceLab API.
2. SourceLab checks visibility and permissions.
3. SourceLab resolves the internal storage identifier.
4. The Lore integration reads the requested tree, file, history, revision, or comparison.
5. SourceLab returns a safe API representation.

### Remote write operation

1. A Lore transport endpoint authenticates the user or token.
2. SourceLab evaluates repository write permission.
3. Lore validates and applies the repository update.
4. SourceLab records activity and schedules follow-up work.

## Storage

### Application metadata

The selected SQL backend stores through SeaORM:

- users and sessions;
- organisations and membership;
- projects and repository records;
- permissions and visibility;
- issues and comments;
- audit records;
- jobs and webhook state.

### Lore repositories

Lore repository data is stored using generated identifiers:

```text
repositories/
├── 00/
│   └── 00a4f2...
├── 01/
│   └── 01bc91...
└── ...
```

User-controlled project or repository names must never become physical paths.

Storage handling must prevent traversal, unsafe symlinks, incomplete creation, and cross-repository access.

## Background jobs

The SourceLab process executes a database-backed job queue internally for:

- repository creation and deletion;
- imports;
- integrity checks;
- archive generation;
- large comparisons;
- webhooks;
- notifications.

The portable baseline uses transactions, status transitions, leases, and retry timestamps expressible on every supported backend.

Backend-specific locking optimisations may be implemented inside the database crate, but must preserve identical observable job semantics. PostgreSQL remains the first backend approved for multi-replica job workers.
