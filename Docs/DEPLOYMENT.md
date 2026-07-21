# SourceLab Development and Deployment

## Supported modes

SourceLab must be runnable without Docker. Docker is a packaging and deployment option, not a development requirement.

Supported modes are:

1. native development with SQLite;
2. native single-node execution with SQLite or PostgreSQL;
3. one SourceLab container with SQLite;
4. one SourceLab container with PostgreSQL as a separate service.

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
3. apply SQLite migrations;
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

## SQLite mode

SQLite is supported for native development and lightweight single-node installations.

Required SQLite settings:

- `PRAGMA foreign_keys = ON`;
- WAL journal mode;
- a busy timeout;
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

PostgreSQL is recommended for hosted, larger, or multi-replica deployments.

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

## Application image

Use a multi-stage build:

1. install frontend dependencies;
2. build the SvelteKit application;
3. build the Rust workspace in release mode;
4. copy the Rust binary and frontend assets into a minimal runtime image;
5. launch one SourceLab process.

The final image should not include frontend development dependencies, Rust build tools, source code, or a permanent Node.js runtime.

## Database migrations

Maintain migrations for both supported backends:

```text
migrations/sqlite
migrations/postgres
```

Commands should select migrations from the `SOURCELAB_DATABASE_URL` scheme.

Migrations must be versioned, repeatable, and tested from an empty database and from the previous supported schema.

SQLite and PostgreSQL integration tests must verify equivalent application behaviour.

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

- the SQLite database file or PostgreSQL data;
- Lore repositories;
- attachments and generated artefacts;
- instance secrets and keys where they are not supplied externally.

Application binaries and images remain disposable.

## Health and readiness

SourceLab exposes:

- liveness: the process is running;
- readiness: the selected database, repository storage, and Lore integration are usable;
- diagnostics: database backend, migration state, repository storage, and Lore integration status.

## Backup and restore

### SQLite

A supported SQLite backup must use the SQLite online backup API or another consistency-safe mechanism. Copying a live database file without coordination is not sufficient.

Back up:

- the SQLite database;
- Lore repository storage;
- attachments;
- instance configuration;
- secrets and signing keys;
- active SourceLab and Lore versions.

### PostgreSQL

Use a PostgreSQL-consistent dump together with repository storage, attachments, configuration, and keys.

For both backends, the backup workflow must coordinate metadata and repository state, and restore must be tested in a clean environment.

## Scaling

SQLite mode is single-instance only.

PostgreSQL is required before adding multiple SourceLab replicas. Dedicated workers, external object storage, and other services are later operational optimisations and must not turn the initial application into unnecessary microservices.
