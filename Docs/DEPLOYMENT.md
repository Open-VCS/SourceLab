# SourceLab Development and Deployment

## Supported modes

SourceLab must be runnable without Docker. Docker is a packaging and deployment option, not a development requirement.

Supported modes are:

1. native development with SQLite;
2. native single-node execution with SQLite, PostgreSQL, MySQL, or a tested MariaDB version;
3. one SourceLab container with SQLite;
4. one SourceLab container with an external SQL database service.

The application must not require separate `sourcelab-web`, `sourcelab-server`, or `lore-server` containers.

## Native development

### Prerequisites

- Rust stable toolchain;
- Node.js and the repository's selected package manager;
- build dependencies required by Lore;
- no Docker daemon;
- no separately installed database server when using SQLite.

### Development configuration

The default development `.env` should use local paths:

```dotenv
SOURCELAB_DATABASE_URL=sqlite://./.data/sourcelab.db?mode=rwc
SOURCELAB_REPOSITORY_ROOT=./.data/repositories
SOURCELAB_ATTACHMENT_ROOT=./.data/attachments
SOURCELAB_API_BIND=127.0.0.1:8080
SOURCELAB_PUBLIC_URL=http://localhost:5173
```

The application must create the `.data` directory where appropriate, but must not create missing parent directories outside the configured application data root.

### One-command development workflow

Provide a root script:

```bash
./scripts/dev.sh
```

It should:

1. validate required tools;
2. create local data directories;
3. apply SeaORM migrations to the SQLite database;
4. start the Actix Web server;
5. start the SvelteKit development server with API proxying;
6. forward termination signals and clean up both processes.

The underlying commands should remain independently usable, for example:

```bash
cargo run -p sourcelab-server -- migrate
cargo run -p sourcelab-server -- serve
npm --prefix apps/web run dev
```

Exact command names may differ, but the repository must document them.

### Native production-style build

Developers must also be able to test the single-process production shape without Docker:

```bash
npm --prefix apps/web run build
cargo run --release -p sourcelab-server -- serve
```

In this mode, Actix Web serves the compiled frontend assets.

## SeaORM configuration

Use SeaORM `Database::connect` with explicit `ConnectOptions` rather than scattering raw pool construction throughout the application.

The database crate should configure:

- connection and acquire timeouts;
- minimum and maximum connections appropriate to the backend;
- idle and lifetime limits;
- SQL logging policy with sensitive values excluded;
- SQLite pragmas and write-concurrency limits;
- application name where the backend supports it.

The runtime backend is selected from `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
postgres://sourcelab:password@127.0.0.1/sourcelab
mysql://sourcelab:password@127.0.0.1/sourcelab
```

## SQLite mode

SQLite is supported for native development and lightweight single-node installations.

Required SQLite settings:

- `PRAGMA foreign_keys = ON`;
- WAL journal mode;
- a busy timeout;
- bounded connection count;
- database and repository data on reliable local storage;
- one active SourceLab application instance per database file.

SQLite is not supported for multi-replica deployments.

A lightweight Docker deployment may contain only one application container:

```text
Docker
└── sourcelab
    ├── SourceLab process
    ├── SQLite database file
    └── Lore repository storage
```

The database file, repositories, and attachments must live on persistent storage.

## PostgreSQL mode

PostgreSQL is the recommended backend for hosted, larger, or multi-replica deployments.

```text
Docker Compose or native services
├── sourcelab
└── postgres
```

Example Compose topology:

```yaml
services:
  sourcelab:
    image: ghcr.io/openvcs/sourcelab:latest
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      SOURCELAB_DATABASE_URL: postgres://sourcelab:change-me@postgres/sourcelab
      SOURCELAB_PUBLIC_URL: https://source.example.com
      SOURCELAB_REPOSITORY_ROOT: /var/lib/sourcelab/repositories
      SOURCELAB_ATTACHMENT_ROOT: /var/lib/sourcelab/attachments
    volumes:
      - sourcelab_repositories:/var/lib/sourcelab/repositories
      - sourcelab_attachments:/var/lib/sourcelab/attachments
    ports:
      - "8080:8080"
    healthcheck:
      test: ["CMD", "sourcelab", "healthcheck"]
      interval: 30s
      timeout: 5s
      retries: 5

  postgres:
    image: postgres:18
    environment:
      POSTGRES_DB: sourcelab
      POSTGRES_USER: sourcelab
      POSTGRES_PASSWORD: change-me
    volumes:
      - sourcelab_postgres:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sourcelab -d sourcelab"]
      interval: 10s
      timeout: 5s
      retries: 10

volumes:
  sourcelab_repositories:
  sourcelab_attachments:
  sourcelab_postgres:
```

This example intentionally has one SourceLab application service.

## MySQL and MariaDB mode

A MySQL-family deployment has the same application topology:

```text
Docker Compose or native services
├── sourcelab
└── mysql or mariadb
```

Use a `mysql://` database URL and a UTF-8 configuration suitable for full Unicode source, user, issue, and project metadata.

A release may claim MySQL support only after migrations, integration tests, backup, and restore have passed against its declared MySQL version.

A release may claim MariaDB support only after the same suite has passed against its declared MariaDB version. Driver compatibility alone is not sufficient evidence.

PostgreSQL remains the recommended and first supported backend for multiple SourceLab replicas.

## Application image

Use a multi-stage build:

1. install frontend dependencies;
2. build the SvelteKit application;
3. build the Rust workspace in release mode;
4. copy the Rust binary and frontend assets into a minimal runtime image;
5. launch one SourceLab process.

The final image should not include frontend development dependencies, Rust build tools, source code, or a permanent Node.js runtime.

## Database migrations

Use one SeaORM migration crate:

```text
migration/
├── Cargo.toml
└── src/
    ├── lib.rs
    ├── main.rs
    └── mYYYYMMDD_HHMMSS_description.rs
```

Migrations should use SeaQuery schema builders to generate backend-appropriate SQL.

When a backend-specific branch is unavoidable, use the database backend reported by the migration manager and implement every supported branch explicitly. Do not silently skip schema work on an unfamiliar backend.

Migrations must be versioned and tested:

- from an empty database;
- from the previous supported schema;
- after an interrupted or failed migration where recovery is expected;
- against SQLite, PostgreSQL, and MySQL;
- against each MariaDB release SourceLab claims to support.

Do not assume migration DDL is transactionally rolled back on every backend.

## Ports and routing

Production SourceLab exposes one public HTTP endpoint for:

- frontend assets;
- REST API routes;
- authentication;
- Lore HTTP transport where supported;
- health and readiness endpoints.

Additional ports should be added only for a real Lore transport requirement such as SSH. They remain endpoints of the same SourceLab application.

During frontend development, Vite may use a separate local port and proxy API requests to Actix Web.

## Persistence

Persistent data includes:

- the SQLite database file or external SQL database data;
- Lore repositories;
- attachments and generated artefacts;
- instance secrets and keys where they are not supplied externally.

Application binaries and images remain disposable.

## Health and readiness

SourceLab exposes:

- liveness: the process is running;
- readiness: the selected database, repository storage, and Lore integration are usable;
- diagnostics: SeaORM backend, migration state, repository storage, and Lore integration status.

## Backup and restore

### SQLite

A supported SQLite backup must use the SQLite online backup API or another consistency-safe mechanism. Copying a live database file without coordination is not sufficient.

### PostgreSQL

Use a PostgreSQL-consistent dump and restore workflow.

### MySQL and MariaDB

Use a database-consistent dump or physical backup method supported by the selected server and deployment model.

### Shared data

Every backend backup must also include:

- Lore repository storage;
- attachments;
- instance configuration;
- secrets and signing keys;
- active SourceLab and Lore versions;
- active database engine and version;
- migration state.

The backup workflow must coordinate metadata and repository state, and restore must be tested in a clean environment for every database family SourceLab claims to support.

## Scaling

SQLite mode is single-instance only.

PostgreSQL is required for the first supported multi-replica SourceLab release. MySQL-family multi-replica support may be added after job claiming, locks, transactions, and consistency are tested under concurrency.

Dedicated workers, external object storage, and other services are later operational optimisations and must not turn the initial application into unnecessary microservices.
