# SourceLab Development and Deployment

## Supported modes

SourceLab must be runnable without Docker. Docker is a packaging and deployment option, not a development requirement.

Supported modes are:

1. native development with SQLite;
2. native single-node execution with SQLite, PostgreSQL, MySQL, or a tested MariaDB version;
3. one SourceLab container with SQLite;
4. one SourceLab container with an external SQL database service.

The application must not require separate `sourcelab-web`, `sourcelab-server`, or `lore-server` containers. One SourceLab process serves the frontend and API and supervises the official `loreserver` child.

## Native development

### Prerequisites

- Go;
- Node.js and the repository's selected package manager;
- the [official Lore CLI](https://github.com/EpicGames/lore/releases) at the version pinned in `config/lore.version` and the matching `loreserver`;
- no Docker daemon;
- no separately installed database server when using SQLite.

Point `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` at the binaries if they are not on `PATH`.

### Development configuration

The default development configuration uses local paths:

```dotenv
SOURCELAB_DATABASE_URL=sqlite://./.data/sourcelab.db?mode=rwc
SOURCELAB_LORE_DATA_ROOT=./.data/lore
SOURCELAB_API_BIND=127.0.0.1:8080
SOURCELAB_PUBLIC_URL=http://localhost:8080
```

The application must create the `.data` directory where appropriate, but must not create missing parent directories outside the configured application data root.

`SOURCELAB_LORE_DATA_ROOT` holds Lore repository data. Keep it on persistent storage.

### One-command development workflow

```bash
npm --prefix apps/web ci
just dev
```

`just dev` builds the SvelteKit frontend, then runs the Go backend with the build output and public URL configured:

```bash
npm --prefix apps/web run build
SOURCELAB_WEB_DIR=apps/web/build SOURCELAB_PUBLIC_URL=http://localhost:8080 go run ./cmd/sourcelab
```

The underlying commands remain independently usable:

```bash
go run ./cmd/sourcelab migrate
go run ./cmd/sourcelab serve
npm --prefix apps/web run dev
```

With no argument, `sourcelab` behaves like `sourcelab serve`.

### Native production-style build

Developers can test the single-process production shape without Docker:

```bash
npm --prefix apps/web run build
go build -o .data/bin/sourcelab ./cmd/sourcelab
SOURCELAB_WEB_DIR=apps/web/build ./.data/bin/sourcelab serve
```

In this mode the Go backend serves the compiled frontend assets.

## Database configuration

The runtime backend is selected from `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
[REDACTED:connection_string]127.0.0.1:5432/sourcelab?sslmode=disable
[REDACTED:connection_string]127.0.0.1:3306/sourcelab
```

The database layer configures connection pooling, backend detection, and dialect-specific behaviour. Sensitive values must not be logged.

GORM's additive `AutoMigrate` builds a fresh schema from the current models. `migrate` is safe to repeat and does not start Lore.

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
    ├── SourceLab process and supervised loreserver
    ├── SQLite database file
    └── Lore repository storage
```

The database file and Lore data must live on persistent storage.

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
    image: ghcr.io/open-vcs/sourcelab:latest
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      SOURCELAB_DATABASE_URL: [REDACTED:connection_string]postgres:5432/sourcelab?sslmode=disable
      SOURCELAB_PUBLIC_URL: https://source.example.com
      SOURCELAB_LORE_DATA_ROOT: /data/lore
      SOURCELAB_LORE_SERVER_BINARY: /usr/local/bin/loreserver
      SOURCELAB_LORE_BIN: /usr/local/bin/lore
    volumes:
      - ./data:/data
    ports:
      - "8080:8080"
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:8080/ready"]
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
      - ./postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sourcelab -d sourcelab"]
      interval: 10s
      timeout: 5s
      retries: 10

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

A release may claim MySQL support only after schema creation, integration tests, backup, and restore have passed against its declared MySQL version.

A release may claim MariaDB support only after the same suite has passed against its declared MariaDB version. Driver compatibility alone is not sufficient evidence.

PostgreSQL remains the recommended and first supported backend for multiple SourceLab replicas.

## Backup and restore

Stop SourceLab before taking a production backup so repository writes are
quiescent, then archive the database and both storage roots in one verified
file:

```bash
sourcelab backup /backups/sourcelab-$(date +%Y%m%dT%H%M%SZ).tar.gz
sourcelab verify /backups/sourcelab-20261206T000000Z.tar.gz
```

The archive records the SourceLab and pinned Lore versions, the database
backend, every archived path, and SHA-256 checksums. PostgreSQL backups require
`pg_dump`; MySQL/MariaDB backups require `mysqldump` or `mariadb-dump`. SQLite
uses a built-in `VACUUM INTO` snapshot.

Restore is destructive and requires `--confirm`:

```bash
sourcelab restore /backups/sourcelab-20261206T000000Z.tar.gz --confirm
```

The archive never contains the Lore signing key, database credentials, or
environment secrets. Back up `SOURCELAB_LORE_SIGNING_KEY_FILE` separately.
See `Docs/BACKUP_RESTORE.md` for the complete procedure, overwrite semantics,
and backend-specific requirements.

## Lore native ports

The supervised `loreserver` publishes its native gRPC (TCP) and QUIC (UDP) ports. Defaults:

```text
SOURCELAB_LORE_PORT=41337
SOURCELAB_LORE_HEALTH_PORT=41339
```

The native binary binds only to loopback by default. The container image sets `SOURCELAB_LORE_BIND_HOST=0.0.0.0` so published container ports reach the child, while the stock Compose file publishes them on host loopback only. Serving native clients from other machines requires:

- publishing the mappings on a non-loopback host address;
- setting `SOURCELAB_PUBLIC_URL` and `SOURCELAB_LORE_PUBLIC_URL` to the externally reachable URLs.

SourceLab remains the token issuer and permission authority and always configures Lore authentication, so the child never runs unauthenticated. The `SOURCELAB_LORE_AUTH_*` values are optional overrides:

```text
SOURCELAB_LORE_AUTH_ISSUER
SOURCELAB_LORE_AUTH_AUDIENCE
SOURCELAB_LORE_AUTH_JWKS_URL
SOURCELAB_LORE_AUTH_RESOURCE_CLAIM
SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID
SOURCELAB_LORE_AUTH_OIDC_RESOURCE_TEMPLATE
```

The effective values are rendered into Lore's `[server.auth]` configuration. See `Docs/LORE_INTEGRATION.md`.

## Lore telemetry

Lore 0.15.0 creates OpenTelemetry `ObservableGauge` instruments for server, IO
pool, and runtime counters. A stock SourceLab deployment configures no OTLP
exporter, so the OpenTelemetry SDK has no meter reader to invoke those
gauge callbacks. On startup the child therefore logs an `ERROR` event with
`log.logger=opentelemetry_sdk`, `name=InstrumentCreationFailed`, and the
message `Callbacks for this ObservableGauge will not be invoked. Check View
Configuration.` for instruments such as
`lore.server.open_file_descriptors` and `lore.io.pool.queued`. This is an
upstream diagnostic, not a SourceLab startup failure: the server still becomes
ready, and **no metrics are emitted without a collector**.

SourceLab drops exactly those events from the forwarded child logs when no
exporter is configured. All other child lines, levels, and ordering are
preserved, and an inherited `RUST_LOG` is left untouched. No Rust logging is
disabled.

To collect Lore metrics, point the managed child at an OTLP collector:

```text
SOURCELAB_LORE_OTLP_ENDPOINT=http://otel-collector:4317
SOURCELAB_LORE_OTLP_QUEUE_SIZE=2048
SOURCELAB_LORE_OTLP_TIMEOUT_MILLIS=10000
```

`SOURCELAB_LORE_OTLP_ENDPOINT` enables the exporter; the queue size and
timeout are optional and default to `2048` and `10000` milliseconds. When the
endpoint is set, SourceLab renders the complete upstream `[telemetry.exporter]`
table (`endpoint`, `queue_size`, and `timeout` are all required), the gauge
callbacks run, and the diagnostic is no longer filtered so any remaining
export failure stays visible. Without a collector, leave the endpoint unset.

## Application image

Use a multi-stage build:

1. install frontend dependencies;
2. build the SvelteKit application;
3. build the Go binary from `./cmd/sourcelab`;
4. copy the Go binary, frontend assets, and the official `lore` and `loreserver` binaries into a minimal runtime image;
5. launch one SourceLab process.

The final image should not include frontend development dependencies, the Go toolchain, source code, or a permanent Node.js runtime.

`docker compose -f docker-compose.yml -f docker-compose.build.yml up --build` builds and starts this image from a source checkout. The base `docker-compose.yml` alone runs the published image, so it also works without the source tree.

CI builds and publishes the same image for `linux/amd64` and `linux/arm64` to `ghcr.io/open-vcs/sourcelab` on pushes to the default branch and on `v*` tags. Pull the published image instead of building it locally:

```bash
docker pull ghcr.io/open-vcs/sourcelab:latest
```

## Ports and routing

Production SourceLab exposes:

- one public HTTP endpoint for frontend assets, REST API routes, authentication, health, and readiness;
- Lore's gRPC and QUIC ports for native clients.

Additional ports should be added only for a real Lore transport requirement. They remain endpoints of the same SourceLab application.

During frontend development, Vite may use a separate local port and proxy API requests to the Go server.

## Persistence

Persistent data includes:

- the SQLite database file or external SQL database data;
- Lore repositories;
- instance secrets and keys where they are not supplied externally.

Application binaries and images remain disposable.

## Health and readiness

SourceLab exposes:

- liveness: `GET /health`, the process is running;
- readiness: `GET /ready`, the database and the supervised Lore process are usable;
- diagnostics: database backend, schema status, and Lore process version and gRPC address.

`/ready` reports a database component and a Lore component. It returns unhealthy when the database cannot be pinged, the Lore process is not configured, the process is shutting down, or Lore readiness fails.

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
- instance configuration;
- secrets and signing keys;
- active SourceLab and Lore versions;
- active database engine and version.

The backup workflow must coordinate metadata and repository state, and restore must be tested in a clean environment for every database family SourceLab claims to support.

## Scaling

SQLite mode is single-instance only.

PostgreSQL is required for the first supported multi-replica SourceLab release. MySQL-family multi-replica support may be added after locking and concurrency behaviour is tested.

Lore's native transport is served by the supervised daemon; a multi-replica deployment must not give independent writable copies of the same repository. Dedicated workers, external object storage, and other services are later operational optimisations and must not turn the initial application into unnecessary microservices.
